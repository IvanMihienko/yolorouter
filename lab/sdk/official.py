"""Public SDK request builders and typed response parsers. No direct HTTP calls."""
from importlib.metadata import version
import json

from common import PDF, PROMPT, WAV, evidence, require, uri


def smoke(url, model, key):
    import anthropic
    import httpx2
    from google import genai
    from google.genai import types
    from openai import OpenAI
    from openai.types.responses import ResponseInputFileParam

    print('INFO', ' '.join(name + '=' + version(name) for name in ('openai', 'anthropic', 'google-genai')))
    paths = []

    def inspect(request):
        require(request.method == 'POST' and str(request.url).startswith(url + '/'), 'non-lab request')
        paths.append(request.url.path)
        body = json.loads(request.content)
        if request.url.path == '/v1/responses':
            parts = body['input'][0]['content']
            require(parts[0] == {'type': 'input_text', 'text': PROMPT}, 'Responses prompt')
            if len(paths) == 2:
                require(parts[1] == {'type': 'input_audio', 'audio_url': uri('audio/wav', WAV)}, 'audio wire')
        require(body.get('model') == model or f'/models/{model}:' in request.url.path, 'alias')

    def transport():
        return httpx2.Client(trust_env=False, follow_redirects=False, timeout=10,
                             event_hooks={'request': [inspect]})

    with OpenAI(base_url=url + '/v1', http_client=transport(), api_key=key, max_retries=0, timeout=10) as client:
        reply = client.chat.completions.create(model=model, messages=[{'role': 'user', 'content': 'ping'}])
        choice, = reply.choices
        require(choice.message.content == 'PONG' and choice.finish_reason == 'stop'
                and reply.usage.total_tokens == 6, 'Chat')
        print('PASS OpenAI Chat')

        # Documented on the wire but not in this SDK's generated input union.
        audio = {'type': 'input_audio', 'audio_url': uri('audio/wav', WAV)}
        parts = [{'type': 'input_text', 'text': PROMPT}, audio]
        reply_audio = client.responses.create(model=model, input=[{'role': 'user', 'content': parts}])
        require(reply_audio.status == 'completed' and reply_audio.usage.input_tokens == 4
                and reply_audio.output_text == evidence(WAV, 'input_audio:audio/wav'), 'Responses audio')
        print('PASS OpenAI Responses audio_url (dictionary passthrough)')

        def pdf_request(data):
            parts = [{'type': 'input_text', 'text': PROMPT}]
            if data is not None:
                parts.append(ResponseInputFileParam(type='input_file', filename='check.pdf',
                                                    file_data=uri('application/pdf', data)))
            response = client.responses.create(model=model, input=[{'role': 'user', 'content': parts}])
            require(response.status == 'completed' and response.usage.input_tokens == 4
                    and response.usage.output_tokens == 2, 'Responses terminal/usage')
            return response.output_text

        expected = evidence(PDF)
        require(pdf_request(PDF) == expected, 'Responses PDF integrity')
        changed = PDF + b'changed'
        for payload, control in ((None, 'PONG'), (changed, evidence(changed))):
            actual = pdf_request(payload)
            require(actual == control and actual != expected, 'negative integrity control')
        print('PASS OpenAI Responses PDF; removed and changed bytes fail original integrity check')

    with anthropic.Anthropic(base_url=url, http_client=transport(), api_key=key, max_retries=0, timeout=10) as claude:
        msg = claude.messages.create(model=model, messages=[{'role': 'user', 'content': 'ping'}], max_tokens=128)
        require(msg.stop_reason == 'end_turn' and msg.content[0].text == 'PONG'
                and msg.usage.input_tokens == 4 and msg.usage.output_tokens == 2, 'Messages')
        print('PASS Anthropic Messages')

    for revision in ('v1beta', 'v1'):
        options = types.HttpOptions(base_url=url, api_version=revision, timeout=10000,
                                    httpx_client=transport(), retry_options=types.HttpRetryOptions(attempts=1))
        with genai.Client(api_key=key, http_options=options) as google:
            content = types.Content(role='user', parts=[types.Part.from_text(text='ping')])
            result = google.models.generate_content(model=model, contents=[content])
            require(result.text == 'PONG' and result.candidates[0].finish_reason == types.FinishReason.STOP
                    and result.usage_metadata.total_token_count == 6, 'generateContent')
            print('PASS Google Gen AI generateContent', revision)
    require(paths == ['/v1/chat/completions'] + ['/v1/responses'] * 4 +
            ['/v1/messages', f'/v1beta/models/{model}:generateContent',
             f'/v1/models/{model}:generateContent'], 'SDK request paths')