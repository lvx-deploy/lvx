"""Private supervisory events. Never use these records to authorize a deployment."""

from contextlib import contextmanager
from datetime import datetime, timezone
import fcntl
import json
import os
import stat
import tempfile
import threading
import time
import uuid



def now():
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def atomic(path, value):
    fd, tmp = tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd, "w") as f:
            json.dump(value, f, sort_keys=True)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, path)
    finally:
        if os.path.exists(tmp):
            os.unlink(tmp)


class Attempt:
    def __init__(self, run, action, expected_status=None):
        self.expected_status = expected_status
        self.run = run
        self.action = action
        self.stop = threading.Event()
        self.guard = threading.Lock()
        self.failed = False
        self.status = run / "status.json"
        self.state = dict(attempt=run.name, invocation=uuid.uuid4().hex, started=now(),
                          action=action, owner="operator", finished=False, phase=action,
                          outcome="RUNNING", controls="status", sequence=0)

    def __enter__(self):
        self.fd = os.open(self.run / "writer.lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
        try:
            fcntl.flock(self.fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            if self.expected_status:
                from .freeze import sha
                if sha(self.status) != self.expected_status:
                    raise ValueError("Approval is stale. Preview this attempt again")
            stream = self.run / "progress.jsonl"
            if stream.exists():
                info = stream.lstat()
                if (not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077 or info.st_uid != os.getuid()
                        or info.st_size > 8 << 20):
                    raise ValueError("Unsafe attempt history")
                for index, line in enumerate(stream.read_bytes().splitlines(keepends=True), 1):
                    if not line.endswith(b"\n") or json.loads(line)["sequence"] != index:
                        raise ValueError("Incomplete attempt history")
                    self.state["sequence"] = index
            self.event(self.action, "RUNNING")
            self.thread = threading.Thread(target=self.beat, daemon=True)
            self.thread.start()
            return self
        except BaseException:
            os.close(self.fd)
            raise

    def beat(self):
        while not self.stop.wait(5):
            try:
                with self.guard:
                    self.publish()
            except OSError:
                self.failed = True
                return

    def publish(self):
        self.state["at"] = now()
        atomic(self.status, self.state)

    def event(self, phase, outcome, operation=None, duration=None, **fields):
        with self.guard:
            seq = self.state["sequence"] + 1
            item = dict(time=now(), sequence=seq, invocation=self.state["invocation"],
                        operation=operation or uuid.uuid4().hex, step=phase, status=outcome)
            if duration is not None:
                item["elapsed_ms"] = duration
            fd = os.open(self.run / "progress.jsonl", os.O_CREAT | os.O_APPEND | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
            with os.fdopen(fd, "a") as f:
                f.write(json.dumps(item) + "\n")
                f.flush()
                os.fsync(f.fileno())
            self.state.update(fields, sequence=seq, phase=phase, outcome=outcome, changed=item["time"])
            self.publish()

    @contextmanager
    def phase(self, name, **fields):
        if self.failed:
            raise OSError("Heartbeat publication failed")
        op, started = uuid.uuid4().hex, time.monotonic()
        self.event(name, "RUNNING", op, **fields)
        try:
            yield
        except BaseException:
            self.event(name, "FAIL", op, int((time.monotonic()-started)*1000), failure=name)
            raise
        else:
            self.event(name, "PASS", op, int((time.monotonic()-started)*1000))

    def __exit__(self, typ, value, tb):
        self.stop.set()
        self.thread.join()
        try:
            self.event(self.action, "FAIL" if typ or self.failed else "PASS", finished=True,
                       controls=self.state.get("next", "status"))
        finally:
            os.close(self.fd)
