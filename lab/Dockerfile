FROM alpine:latest
ARG TARGETARCH
COPY --chmod=755 yolorouter-${TARGETARCH} /usr/local/bin/yolorouter
COPY --chmod=755 mock-${TARGETARCH} /usr/local/bin/mock-provider
ENV YOLOROUTER_IN_DOCKER=1
WORKDIR /lab
ENTRYPOINT ["/usr/local/bin/yolorouter"]
CMD ["serve"]
