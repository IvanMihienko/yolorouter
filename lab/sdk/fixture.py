"""Standalone loopback contract double. Not a router, not gateway evidence."""
import base64
from contextlib import contextmanager
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from threading import Thread

from common import DISPATCHES, require


class Handler(BaseHTTPRequestHandler):
    def log_message(self, format, *args):
        pass

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        if self.path == '/api/show':  # local model metadata, not inference
            self.send_error(404)
            return
        self.server.observed.append(self.path)
        if self.server.capture is not None:
            request = {'path': self.path, 'body': body}
            if 'anthropic-version' in self.headers:
                request['anthropic-version'] = self.headers['anthropic-version']
            self.server.capture.append(request)
        model = 'lab-sdk-fixture'
        text = 'PONG'
        usage = dict(input_tokens=4, output_tokens=2, total_tokens=6)
        if self.path == '/v1/responses':
            parts = body['input'][0]['content']
        elif self.path == '/v1/chat/completions':
            parts = body['messages'][-1]['content']
        else:
            parts = None
        if isinstance(parts, list) and len(parts) == 2:
            head, file = parts
            data = file['audio_url'] if file['type'] == 'input_audio' else file.get('file', file)['file_data']
            prefix, payload = data.split(';base64,')
            digest = hashlib.sha256(base64.b64decode(payload, validate=True)).hexdigest()
            text = 'user|text:' + hashlib.sha256(head['text'].encode()).hexdigest()
            kind = 'input_audio' if file['type'] == 'input_audio' else 'file'
            text += '|' + kind + ':' + prefix.removeprefix('data:') + ':' + digest

        if self.path == '/v1/responses':
            part = dict(type='output_text', text=text, annotations=[])
            message = dict(type='message', role='assistant', content=[part], status='completed')
            reply = dict(object='response', id='resp_lab', model=model, status='completed',
                         output=[message], usage=usage)
        elif self.path == '/v1/chat/completions':
            message = dict(role='assistant', content=text)
            reason = 'stop'
            if body.get('tools'):
                function = dict(name='get_weather', arguments='{"location":"Beijing"}')
                call = dict(type='function', id='call_lab', function=function)
                message = dict(role='assistant', tool_calls=[call])
                reason = 'tool_calls'
            elif body['messages'][-1]['role'] == 'tool':
                last = body['messages'][-1]
                require(last['tool_call_id'] == 'call_lab' and json.loads(last['content']) ==
                        {'fixture': 'sunny', 'location': 'Beijing'}, 'bad replay at fixture')
            reply = dict(id='chatcmpl-lab', model=model, object='chat.completion',
                         choices=[dict(index=0, message=message, finish_reason=reason)],
                         usage=dict(prompt_tokens=4, completion_tokens=2, total_tokens=6))
        elif self.path == '/v1/messages':
            reply = dict(type='message', id='msg_lab', role='assistant', model=model, usage=usage,
                         content=[dict(type='text', text=text)], stop_reason='end_turn')
        elif self.path in (f'/v1beta/models/{model}:generateContent', f'/v1/models/{model}:generateContent'):
            content = dict(role='model', parts=[dict(text=text)])
            reply = dict(candidates=[dict(index=0, content=content, finishReason='STOP')],
                         usageMetadata=dict(promptTokenCount=4, candidatesTokenCount=2, totalTokenCount=6))
        else:
            self.send_error(404)
            return
        if body.get('stream'):
            self.send_response(200)
            self.send_header('Content-Type', 'text/event-stream')
            self.end_headers()
            for delta, finish in [(message, None), ({}, reason)]:
                chunk = dict(id='chatcmpl-lab', model=model, object='chat.completion.chunk',
                             choices=[dict(index=0, delta=delta, finish_reason=finish)])
                self.wfile.write(('data: ' + json.dumps(chunk) + '\n\n').encode())
            self.wfile.write(b'data: [DONE]\n\n')
            return
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.end_headers()
        self.wfile.write(json.dumps(reply).encode())


@contextmanager
def fixture(expected=DISPATCHES, capture=None):
    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server:
        server.observed = []
        server.capture = capture
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.server_port, 'lab-sdk-fixture', 'synthetic-only'
            require(len(server.observed) == expected, 'unexpected fixture dispatch count')
        finally:
            server.shutdown()
            thread.join()
