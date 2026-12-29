"""Hermes library integration; no CLI, login or working profile."""
import json
from importlib.metadata import version

from common import PDF, PROMPT, ROOT, WAV, evidence, require, uri


def adapters(url, model, key):
    from agent.anthropic_message_convert import convert_messages_to_anthropic
    from agent.codex_responses_adapter import _chat_messages_to_responses_input as responses
    from agent.transports.chat_completions import ChatCompletionsTransport
    from tools.vision_tools import _media_messages
    from openai import OpenAI

    def history(part):
        return [{'role': 'user', 'content': [{'type': 'text', 'text': PROMPT}, part]}]

    image = uri('image/png', (ROOT / 'lab/fixtures/red.png').read_bytes())
    pictures = history({'type': 'image_url', 'image_url': {'url': image}})
    require(responses(pictures)[0]['content'][1]['image_url'] == image, 'Responses image')
    _, messages = convert_messages_to_anthropic(pictures)
    block = messages[0]['content'][1]
    require(block['type'] == 'image' and block['source']['data'] == image.split(',')[1], 'Messages image')
    video = uri('video/mp4', b'synthetic video marker')
    parts = _media_messages(PROMPT, 'video_url', video)
    require(parts[0]['content'][1]['video_url']['url'] == video, 'auxiliary video')
    try:
        responses(parts)
    except ValueError:
        pass
    else:
        raise AssertionError('review changed video policy')
    audio = history({'type': 'input_audio', 'input_audio': {'format': 'wav', 'data': uri('audio/wav', WAV).split(',')[1]}})
    audio_items = responses(audio)
    require(audio_items[0]['content'] == [{'type': 'input_text', 'text': PROMPT}], 'review audio policy')
    print('PASS Hermes image: Messages + Responses; auxiliary video retained; Responses video rejected, audio omitted')

    pdf = history({'type': 'file', 'file': {'filename': 'check.pdf', 'file_data': uri('application/pdf', PDF)}})
    chat = ChatCompletionsTransport().convert_messages(pdf)
    items = responses(pdf)
    require(items[0]['content'] == [{'type': 'input_text', 'text': PROMPT}], 'review PDF policy')
    with OpenAI(api_key=key, base_url=url + '/v1', max_retries=0, timeout=10) as client:
        choice = client.chat.completions.create(model=model, messages=chat).choices[0]
        require(choice.finish_reason == 'stop' and choice.message.content == evidence(PDF), 'Chat PDF')
        for converted in (items, audio_items):
            reply = client.responses.create(model=model, input=converted)
            require(reply.status == 'completed' and reply.output_text == 'PONG', 'missing attachment control')
    print('PASS R12 Hermes adapter: Chat PDF intact; Responses lost PDF and WAV before HTTP, text-only replies')


def cycle(url, model, key):
    from run_agent import AIAgent
    from tools.registry import registry

    calls = []
    requests = []
    schema = {'name': 'get_weather', 'description': 'Return a synthetic weather marker.',
              'parameters': {'type': 'object', 'properties': {'location': {'type': 'string'}},
                             'required': ['location']}}

    def weather(args, **kwargs):
        calls.append(args)
        # The lab mock always requests a tool if offered. It is single-use.
        agent.tools = []
        agent.valid_tool_names = set()
        return json.dumps({'fixture': 'sunny', 'location': args['location']})

    registry.register('get_weather', 'lab_weather', schema, weather)
    agent = AIAgent(model=model, provider='custom', api_mode='chat_completions',
                    base_url=url + '/v1', api_key=key, enabled_toolsets=['lab_weather'],
                    skip_context_files=True, skip_memory=True, skip_background_review=True,
                    quiet_mode=True, max_iterations=3, run_budget_seconds=25, max_tokens=128)
    # Explicitly narrow the per-agent surface; discovery can add default tools.
    agent.tools = [{'type': 'function', 'function': schema}]
    agent.valid_tool_names = {'get_weather'}

    def observe(request):
        require(str(request.url) == url + '/v1/chat/completions', 'unexpected route')
        body = json.loads(request.content)
        require(body['model'] == model, 'alias')
        requests.append(body)

    import httpx
    from unittest.mock import patch
    send = httpx.Client.send

    def record(client, request, **kwargs):
        observe(request)
        return send(client, request, **kwargs)

    with patch.object(httpx.Client, 'send', record):
        result = agent.run_conversation('Call get_weather for Beijing, then finish.')
    require(result['completed'] and not result.get('failed'), 'agent completion')
    require(calls == [{'location': 'Beijing'}] and len(requests) == 2, 'tool count')
    first, second = requests
    require(first['messages'][-1] == second['messages'][-3] and first['messages'][-1]['role'] == 'user',
            'original user replay')
    require(first.get('stream') and second.get('stream'), 'expected two streaming turns')
    require([t['function']['name'] for t in first['tools']] == ['get_weather'] and not second.get('tools'),
            'one-shot tool')
    assistant, tool = second['messages'][-2:]
    call, = assistant['tool_calls']
    require(assistant['role'] == 'assistant' and call['id'] == 'call_lab' and call['type'] == 'function'
            and call['function']['name'] == 'get_weather' and json.loads(call['function']['arguments']) == calls[0],
            'assistant replay')
    require(tool['role'] == 'tool' and tool['tool_call_id'] == call['id']
            and json.loads(tool['content']) == {'fixture': 'sunny', 'location': 'Beijing'}, 'result replay')
    require(result['final_response'] == 'PONG', 'final answer')
    print('PASS Hermes AIAgent: call_lab -> get_weather once -> matching tool result -> PONG')


def smoke(url, model, key):
    print('INFO Hermes dependencies: openai', version('openai'), 'anthropic', version('anthropic'))
    adapters(url, model, key)
    cycle(url, model, key)
