"""One persistent, restartable inference process with real wall-time/RSS limits."""
import asyncio
import multiprocessing as mp
import threading
import time

import psutil


class WorkerFailure(Exception):
    def __init__(self, code, status=503):
        self.code, self.status = code, status


def worker_main(pipe, config):
    try:
        from .service_engine import Engine
        engine = Engine(config)
        pipe.send({"health": engine.health()})
        while True:
            data = pipe.recv()
            if data is None:
                return
            try:
                result = engine.match(data)
                pipe.send({"response": result, "health": engine.health()})
            except Exception:
                pipe.send({"failure": "INFERENCE_FAILED", "health": engine.health()})
    except (EOFError, BrokenPipeError):
        pass
    finally:
        pipe.close()


class Worker:
    def __init__(self, config, deadline=2., memory_mib=768, startup_deadline=20., target=worker_main):
        self.config, self.deadline, self.memory_mib, self.startup_deadline = config, deadline, memory_mib, startup_deadline
        self.target = target
        self.process = self.pipe = None
        self.io_thread = None
        self.health = {"status": "unavailable", "ml_ready": False, "reason_code": "NOT_STARTED", "high_enabled": False, "model_load_count": 0, "completed_requests": 0}
        self.gate = threading.Lock()
        self.peak_rss_mib = 0.

    def _stop(self):
        # Terminate/join the ONLY remote pipe peer first. This releases a blocked
        # send or a recv waiting for a partial frame. Do not close/reuse the local
        # connection or release admission while its I/O thread is still running.
        if self.process is not None:
            if self.process.is_alive():
                self.process.terminate()
            self.process.join(timeout=1)
            if self.process.is_alive():
                self.process.kill()
                self.process.join()
        if self.io_thread is not None:
            self.io_thread.join()
            self.io_thread = None
        if self.process is not None:
            self.process.close()
            self.process = None
        if self.pipe is not None:
            self.pipe.close()
            self.pipe = None

    def _check_usage(self):
        if self.process is None or not self.process.is_alive():
            raise WorkerFailure("WORKER_UNAVAILABLE")
        try:
            rss = psutil.Process(self.process.pid).memory_info().rss/1048576
        except psutil.Error:
            raise WorkerFailure("WORKER_UNAVAILABLE")
        self.peak_rss_mib = max(self.peak_rss_mib, rss)
        if rss > self.memory_mib:
            raise WorkerFailure("MEMORY_LIMIT_EXCEEDED")

    def _io_call(self, operation, deadline):
        # Connection.send AND recv may block, even after poll() says readable.
        # Keep the watchdog on a separate control thread for the whole operation,
        # including serialization, pipe backpressure and receiving the full frame.
        # Payloads are bounded native structures from the request/response schema.
        due = time.monotonic()+deadline
        done, result = threading.Event(), {}
        def invoke():
            try:
                result["value"] = operation()
            except Exception as error:
                result["error"] = error
            finally:
                result["finished_at"] = time.monotonic()
                done.set()
        self.io_thread = threading.Thread(target=invoke, name="matcher-ipc", daemon=True)
        self.io_thread.start()
        while True:
            self._check_usage()
            if done.is_set():
                if result["finished_at"] > due:
                    raise WorkerFailure("INFERENCE_TIMEOUT", 504)
                self.io_thread.join()
                self.io_thread = None
                if "error" in result:
                    raise result["error"]
                return result["value"]
            remaining = due-time.monotonic()
            if remaining <= 0:
                raise WorkerFailure("INFERENCE_TIMEOUT", 504)
            done.wait(min(.02, remaining))

    def _receive(self, deadline):
        return self._io_call(self.pipe.recv, deadline)

    def _start(self):
        self._stop()
        context = mp.get_context("spawn")
        self.pipe, child = context.Pipe()
        self.process = context.Process(target=self.target, args=(child, self.config), daemon=True)
        self.process.start()
        child.close()
        first = self._receive(self.startup_deadline)
        self.health = first["health"]

    async def start(self):
        try:
            await asyncio.to_thread(self._start)
        except Exception as error:
            await asyncio.to_thread(self._stop)
            self.health = {"status": "unavailable", "ml_ready": False, "reason_code": error.code if isinstance(error, WorkerFailure) else "WORKER_UNAVAILABLE", "high_enabled": False, "model_load_count": 0, "completed_requests": 0}

    def _exchange(self, data):
        try:
            if self.process is None or not self.process.is_alive():
                self._start()
            pipe = self.pipe
            def transfer():
                pipe.send(data)
                return pipe.recv()
            reply = self._io_call(transfer, self.deadline)
            self.health = reply["health"]
            if "failure" in reply:
                raise WorkerFailure(reply["failure"])
            return reply["response"]
        except Exception as error:
            self._stop()
            failure = error if isinstance(error, WorkerFailure) else WorkerFailure("WORKER_UNAVAILABLE")
            self.health = {"status": "unavailable", "ml_ready": False, "reason_code": failure.code, "high_enabled": False, "model_load_count": 0, "completed_requests": 0}
            raise failure
        finally:
            # Held by the actual exchange, including when an HTTP task disconnects.
            self.gate.release()

    async def submit(self, data):
        if not self.gate.acquire(blocking=False):
            raise WorkerFailure("MATCHER_BUSY", 503)
        job = asyncio.create_task(asyncio.to_thread(self._exchange, data))
        try:
            return await asyncio.shield(job)
        except asyncio.CancelledError:
            # Observe a possible timeout after the HTTP client disconnects, while
            # keeping admission held until the actual exchange finally exits.
            job.add_done_callback(lambda future: future.exception() if not future.cancelled() else None)
            raise

    async def close(self):
        # Shutdown waits for an admitted exchange to finish (bounded by deadlines).
        def finish():
            with self.gate:
                self._stop()
        await asyncio.to_thread(finish)
