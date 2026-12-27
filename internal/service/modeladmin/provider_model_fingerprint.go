package modeladmin

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"gorm.io/gorm"

	"github.com/yolorouter/yolorouter/internal/gateway"
	"github.com/yolorouter/yolorouter/internal/protocols"
	"github.com/yolorouter/yolorouter/internal/providerproto"
	"github.com/yolorouter/yolorouter/internal/repository"
	"github.com/yolorouter/yolorouter/internal/service/providerclient"
	"github.com/yolorouter/yolorouter/pkg/errcode"
	"github.com/yolorouter/yolorouter/pkg/logger"
	"go.uber.org/zap"
)

// Keep SDK raw output, error bodies and alternate candidates out of the admin API.
type FingerprintSample struct {
	Index     int    `json:"index"`
	State     string `json:"state"`
	Category  string `json:"category,omitempty"`
	Status    int    `json:"status"`
	Finish    string `json:"finish"`
	Chars     int    `json:"chars"`
	Expected  int    `json:"expected_count"`
	Parsed    int    `json:"parsed_numbers"`
	Accepted  bool   `json:"accepted"`
	ElapsedMs int64  `json:"elapsed_ms"`
}
type ModelFingerprintRound struct {
	Round       int                 `json:"round"`
	Decision    string              `json:"decision"`
	Prediction  string              `json:"prediction"`
	Probability *float64            `json:"probability"`
	Samples     []FingerprintSample `json:"samples"`
}
type ProviderModelFingerprint struct {
	Model       string                  `json:"model"`
	BankBuiltAt string                  `json:"bank_built_at"`
	ElapsedMs   int64                   `json:"elapsed_ms"`
	Rounds      []ModelFingerprintRound `json:"rounds"`
}

// Bound concurrent runs and serialize the shared detector. A failed or cancelled
// first load must not poison future attempts.
var fingerprintSlot = make(chan struct{}, 1)
var fingerprintBank *lmfpd.Detector

type fingerprintClient interface {
	FingerprintSample(context.Context, protocols.ProtocolID, string, string, string, string) providerclient.FingerprintReply
}

type FingerprintProgress struct {
	Round  int               `json:"round"`
	Sample FingerprintSample `json:"sample"`
}

func fingerprintErrorCategory(status int, finish string) string {
	switch {
	case status == 402 || status == 429:
		return "quota_or_rate_limit"
	case status == 401 || status == 403:
		return "authentication_or_policy"
	case status >= 500:
		return "upstream_server"
	case status >= 400:
		return "request_rejected"
	case finish == "timeout":
		return "timeout"
	case finish == "transport_error":
		return "network"
	case finish == "stream_error" || finish == "decode_error" || finish == "truncated":
		return "stream"
	case finish == "length":
		return "output_limit"
	case finish == "busy":
		return "local_capacity"
	case finish != "stop":
		return "incomplete"
	default:
		return ""
	}
}

func (s *ModelService) FingerprintProviderModel(ctx context.Context, providerID uint, name string, progress func(FingerprintProgress)) (ProviderModelFingerprint, error) {
	var out ProviderModelFingerprint
	if strings.TrimSpace(name) == "" {
		return out, errors.New("empty upstream model name")
	}
	ctx, cancel := context.WithTimeout(ctx, 260*time.Second)
	defer cancel()
	select {
	case fingerprintSlot <- struct{}{}:
		defer func() { <-fingerprintSlot }()
	default:
		return out, errors.New("fingerprint already in progress")
	}
	started := time.Now()
	client, ok := s.client.(fingerprintClient)
	if !ok {
		return out, errors.New("fingerprint transport unavailable")
	}
	provider, err := repository.FindProviderByID(s.db, providerID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, errcode.ErrProviderNotFound
	}
	if err != nil {
		return out, err
	}
	keys, err := repository.ListProviderKeysByProvider(s.db, providerID)
	if err != nil {
		return out, err
	}
	secret, err := s.decryptHighestPriorityAvailableKey(keys, provider.DestinationVersion)
	if err != nil {
		return out, err
	}
	if fingerprintBank == nil {
		opt := lmfpd.LoadOptions{}
		if path := os.Getenv("YOLOROUTER_FINGERPRINT_BANK"); path != "" {
			opt.Cache = path
			opt.TTL = 100 * 365 * 24 * time.Hour
		}
		loadCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		fingerprintBank, err = lmfpd.Load(loadCtx, opt)
		stop()
		if err != nil {
			return out, errors.New("fingerprint bank unavailable")
		}
	}
	target := providerproto.VerificationTargets(provider.ProviderType, provider.ProtocolEndpoints, provider.BaseURL)[0]
	ctx = gateway.WithUpstreamProxyStance(ctx, gateway.UpstreamProxyStance{Mode: provider.ProxyMode, URL: provider.ProxyURL})
	out.Model = name
	out.BankBuiltAt = fingerprintBank.BuiltAt()
	for n := 1; n <= 2; n++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		questions, err := lmfpd.GenerateChallenges(3)
		if err != nil {
			return out, err
		}
		round := ModelFingerprintRound{Round: n, Decision: "unscorable", Samples: make([]FingerprintSample, len(questions))}
		for i, q := range questions {
			round.Samples[i] = FingerprintSample{Index: i + 1, State: "pending", Expected: q.ExpectedCount}
			if progress != nil {
				progress(FingerprintProgress{Round: n, Sample: round.Samples[i]})
			}
		}
		answers := make([]lmfpd.Output, len(questions))
		var wg sync.WaitGroup
		for i, q := range questions {
			wg.Go(func() {
				start := time.Now()
				running := FingerprintSample{Index: i + 1, State: "running", Expected: q.ExpectedCount}
				round.Samples[i] = running
				if progress != nil {
					progress(FingerprintProgress{Round: n, Sample: running})
				}
				r := client.FingerprintSample(ctx, target.Proto, target.URL, secret, name, q.Prompt)
				sample := FingerprintSample{Index: i + 1, State: "done", Status: r.Status, Finish: r.Finish, Category: fingerprintErrorCategory(r.Status, r.Finish), Chars: utf8.RuneCountInString(r.Text), ElapsedMs: time.Since(start).Milliseconds(), Expected: q.ExpectedCount, Parsed: len(lmfpd.ParseNumbers(r.Text))}
				if sample.Finish != "stop" || sample.Status != 200 {
					logger.Warn("fingerprint sample failed",
						zap.Uint("provider_id", providerID),
						zap.String("model", name),
						zap.Int("round", n),
						zap.Int("sample", i+1),
						zap.Int("status", r.Status),
						zap.String("finish", r.Finish),
						zap.String("category", sample.Category),
						zap.Int64("elapsed_ms", sample.ElapsedMs))
				}
				round.Samples[i] = sample
				if progress != nil {
					progress(FingerprintProgress{Round: n, Sample: sample})
				}
				answers[i].ExpectedCount = q.ExpectedCount
				if r.Status == 200 && r.Finish == "stop" {
					answers[i].Text = r.Text
				}
			})
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if a, err := fingerprintBank.Analyze(answers, false); err == nil && a != nil {
			round.Decision = a.Decision
			round.Prediction = a.Prediction
			round.Probability = a.Probability
			for i, d := range a.Diagnostics {
				if i < len(round.Samples) {
					round.Samples[i].Accepted = d.Accepted
				}
			}
		}
		out.Rounds = append(out.Rounds, round)
	}
	out.ElapsedMs = time.Since(started).Milliseconds()
	return out, nil
}
