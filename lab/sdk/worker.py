"""Private entry point: only the controller supplies a lab grant over stdin."""
import json
from pathlib import Path
import sys
import traceback

sys.path.insert(0, str(Path(__file__).resolve().parent))
from common import restrict


def main():
    config = json.load(sys.stdin)
    port = config['port']
    restrict(port)
    if config['client'] in ('earlier', 'current'):
        from revisions import send
        return send(config['client'], port, config['model'], config['key'])
    if config['client'] == 'hermes':
        sys.path.insert(0, config['source'])
        from hermes_smoke import smoke
    else:
        from official import smoke
    smoke(f'http://127.0.0.1:{port}', config['model'], config['key'])


if __name__ == '__main__':
    try:
        main()
    except BaseException as error:
        # Never copy SDK errors, headers, bodies or agent logging to the report.
        frames = traceback.extract_tb(error.__traceback__)
        frame = frames[-2] if frames[-1].name == 'require' else frames[-1]
        print('FAIL', type(error).__name__, Path(frame.filename).name, frame.lineno,
              getattr(error, 'status_code', None))
        raise SystemExit(1)
