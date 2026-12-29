"""R04: regenerate or compare receiver snapshots from two isolated SDK generations."""
import argparse
from importlib.metadata import version
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from common import require


def send(generation, port, model, key):
    # Called only in the restricted worker. Let each SDK pick its API revision.
    import anthropic
    from google import genai
    from google.genai import types
    from openai import OpenAI

    url = f'http://127.0.0.1:{port}'
    earlier = generation == 'earlier'
    messages = [{'role': 'user', 'content': 'ping'}]
    with OpenAI(base_url=url + '/v1', api_key=key, max_retries=0, timeout=10) as client:
        limit = {'max_tokens': 64} if earlier else {'max_completion_tokens': 64}
        extension = {'provider': {'require_parameters': True}}
        for extra in ({}, {'extra_body': extension}):
            chat = client.chat.completions.create(model=model, messages=messages, **limit, **extra)
            choice, = chat.choices
            require(choice.message.content == 'PONG' and choice.finish_reason == 'stop'
                    and chat.usage.total_tokens == 6, 'Chat reply')

        options = {} if earlier else {'storage_routing': {'routing_key': 'lab-only'}}
        reply = client.responses.create(model=model, input=messages, store=False,
                                        max_output_tokens=64, **options)
        require(reply.output_text == 'PONG' and reply.status == 'completed'
                and reply.usage.total_tokens == 6, 'Responses reply')

    sampling = {'temperature': 0.25} if earlier else {'speed': 'standard'}
    with anthropic.Anthropic(base_url=url, api_key=key, max_retries=0, timeout=10) as claude:
        msg = claude.messages.create(model=model, messages=messages, max_tokens=64, **sampling)
        require(msg.content[0].text == 'PONG' and msg.stop_reason == 'end_turn'
                and msg.usage.input_tokens == 4 and msg.usage.output_tokens == 2, 'Messages reply')

    options = types.HttpOptions(base_url=url, timeout=10000, retry_options=types.HttpRetryOptions(attempts=1))
    with genai.Client(api_key=key, http_options=options) as google:
        reply = google.models.generate_content(model=model, contents='ping',
                                              config=types.GenerateContentConfig(max_output_tokens=64))
        require(reply.text == 'PONG' and reply.candidates[0].finish_reason == types.FinishReason.STOP
                and reply.usage_metadata.total_token_count == 6, 'Gemini reply')


def check_wire(requests, earlier):
    chat, extension, responses, messages, gemini = requests
    require(chat['path'] == extension['path'] == '/v1/chat/completions'
            and 'provider' not in chat['body'] and extension['body'] == {
                **chat['body'], 'provider': {'require_parameters': True}}, 'intermediary extension leaked')
    require(responses['path'] == '/v1/responses' and responses['body']['store'] is False
            and ('storage_routing' in responses['body']) == (not earlier), 'Responses routing')
    revision = '2023-06-01' if earlier else '2026-10-21'
    require(messages['path'] == '/v1/messages' and messages['anthropic-version'] == revision
            and ('temperature' in messages['body']) == earlier
            and ('speed' in messages['body']) == (not earlier), 'Messages revision')
    api = 'v1beta' if earlier else 'v1'  # No explicit version override in send().
    require(gemini['path'] == f'/{api}/models/lab-sdk-fixture:generateContent', 'Gemini default API')


def main():
    from fixture import fixture
    from run import SCRATCH, worker

    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('generation', choices=['earlier', 'current'])
    parser.add_argument('--write', action='store_true', help='replace the selected synthetic snapshot')
    args = parser.parse_args()
    earlier = args.generation == 'earlier'
    lock = HERE / ('requirements-earlier.txt' if earlier else 'requirements.txt')
    pins = dict(line.split('==') for line in lock.read_text().splitlines())
    packages = {name: version(name) for name in ('openai', 'anthropic', 'google-genai')}
    require(all(pins[name] == installed for name, installed in packages.items()), 'wrong SDK versions')
    SCRATCH.mkdir(parents=True, exist_ok=True)
    requests = []
    with fixture(expected=5, capture=requests) as grant:
        worker(args.generation, sys.executable, None, *grant)
    check_wire(requests, earlier)
    snapshot = {'packages': packages, 'requests': requests}
    path = HERE / f'{args.generation}.json'
    content = json.dumps(snapshot, indent=2, sort_keys=True) + '\n'
    if args.write:
        path.write_text(content, encoding='utf-8')
    require(path.read_text(encoding='utf-8') == content, f'{path.name} differs from loopback requests')
    print(f'PASS {args.generation}: {packages}, {len(requests)} loopback requests')


if __name__ == '__main__':
    main()
