"""Observe the provider to EOF even if the engine cancels its own connection.

Only the measurement proxy changes. No request retries, no new model calls,
no extra time for the foreground task, no stored prompts or response bodies.
"""

from contextlib import contextmanager
from pathlib import Path
import sys
import threading
import time
from unittest.mock import patch
import uuid

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "acceptance"))
import experiment as ex


class Delivery:
    """A downstream disconnect is distinct from an upstream failure."""

    def __init__(self, writer):
        self.writer = writer
        self.detail = {"id": uuid.uuid4().hex, "closed": "", "undelivered": 0}

    def __getattr__(self, name):
        return getattr(self.writer, name)

    def write(self, data):
        if not self.detail["closed"]:
            try:
                return self.writer.write(data)
            except (BrokenPipeError, ConnectionResetError) as e:
                self.detail["closed"] = type(e).__name__
        self.detail["undelivered"] += len(data)
        return len(data)

    def flush(self):
        if not self.detail["closed"]:
            try:
                self.writer.flush()
            except (BrokenPipeError, ConnectionResetError) as e:
                self.detail["closed"] = type(e).__name__


class Activity:
    def __init__(self):
        self.lock = threading.Condition()
        self.last = time.monotonic()
        self.active = 0
        self.receipts = []
        self.handlers = threading.local()
        self.waited = False
        self.quiet = False

    def wait(self, budget=120, stable=1.0):
        # Already outside the foreground deadline. Give the session summary
        # and review time to finish before terminating the owned engine.
        deadline = time.monotonic() + budget
        with self.lock:
            self.waited = True
            self.last = time.monotonic()
            while True:
                now = time.monotonic()
                delay = stable - (now - self.last)
                if self.active == 0 and delay <= 0:
                    self.quiet = True
                    return
                if now >= deadline:
                    return
                self.lock.wait(min(deadline - now, stable if self.active else delay))

    def install(self, server):
        activity = self

        class Metered(server.RequestHandlerClass):
            def forward(self):
                self.wfile = Delivery(self.wfile)
                activity.handlers.delivery = self.wfile.detail
                with activity.lock:
                    activity.active += 1
                try:
                    super().forward()
                finally:
                    with activity.lock:
                        activity.receipts.append(dict(self.wfile.detail))
                        activity.active -= 1
                        activity.last = time.monotonic()
                        activity.lock.notify_all()

        server.RequestHandlerClass = Metered
        # server_close must join the provider reader before wire.jsonl is read.
        server.daemon_threads = False
        server.block_on_close = True

    def inspect(self, original, body):
        info = original(body)
        detail = self.handlers.delivery
        detail["model"] = True
        system = "\n".join(
            m.get("content") or ""
            for m in body.get("messages", [])
            if m.get("role") == "system"
        )
        return dict(
            info,
            delivery=detail["id"],
            full="All KNOWLEDGE.md paragraphs." in system,
            partial="KNOWLEDGE.md may be partial." in system,
        )


def toggle(config, off):
    if not off:
        return config
    key = "    relevant_context: true\n"
    if config.count(key) != 1:
        raise ValueError("cannot identify relevant context switch")
    return config.replace(key, "    relevant_context: false\n")


@contextmanager
def measured():
    # One worker owns one engine and its associated proxy. The global hooks
    # are installed once for the entire pool, never once per thread.
    worker = threading.local()
    measure, make, stop, render = (
        ex.measure,
        ex.gateway.make_server,
        ex.study.stop_owned,
        ex.config,
    )

    def instrument(case, arm, rep, binary, provider, dest):
        worker.off = dest.name == "O"
        worker.state = Activity()
        result = measure(case, "B" if worker.off else arm, rep, binary, provider, dest)
        a = worker.state
        ex.save(
            dest / "delivery.json",
            dict(
                off=worker.off,
                waited=a.waited,
                quiet=a.quiet,
                build=dest.name,
                active=a.active,
                receipts=a.receipts,
            ),
        )
        return result

    def make_server(*args, inspect_model, **kwargs):
        a = worker.state
        server = make(
            *args, inspect_model=lambda body: a.inspect(inspect_model, body), **kwargs
        )
        a.install(server)
        return server

    def config(provider, memory):
        return toggle(render(provider, memory), worker.off)

    def stop_owned(engine):
        worker.state.wait()
        return stop(engine)

    with (
        patch.object(ex, "measure", instrument),
        patch.object(ex.gateway, "make_server", make_server),
        patch.object(ex, "config", config),
        patch.object(ex.study, "stop_owned", stop_owned),
    ):
        yield
