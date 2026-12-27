"""Runs verification jobs inside a sandbox container, one JSON line per job.

Starting a container costs far more than running an exercise script. This keeps
one container and gives each job what a new one would: no other processes, an
empty workspace, and an empty /tmp.
"""

import base64
import ctypes
import io
import json
import os
import shutil
import signal
import subprocess
import sys
import tarfile
import threading

WORKSPACE = "/workspace"
SECONDS = 10
MAX_OUTPUT = 2 << 20
MAX_SNAPSHOT = 16 << 20
MAX_FILES = 4096
MAX_ARCHIVE = 32 << 20
PR_SET_CHILD_SUBREAPER = 36


def stop_all():
    """Kill everything the job started. Orphans become our children, so waiting
    for every child proves that nothing is left."""
    try:
        os.kill(-1, signal.SIGKILL)  # spares this process and the container's init
    except ProcessLookupError:
        pass
    while True:
        try:
            os.waitpid(-1, 0)
        except ChildProcessError:
            return


def clear(directory):
    for parent, names, _ in os.walk(directory):
        for name in names:
            path = os.path.join(parent, name)
            if not os.path.islink(path):
                os.chmod(path, 0o700)
    with os.scandir(directory) as entries:
        for entry in entries:
            if entry.is_dir(follow_symlinks=False):
                shutil.rmtree(entry.path)
            else:
                os.unlink(entry.path)


def clear_temporary():
    clear("/tmp")
    clear("/dev/shm")


def run(argv, stdin):
    process = subprocess.Popen(
        argv, cwd=WORKSPACE, start_new_session=True,
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    problems = []

    def abort(problem):
        problems.append(problem)
        try:
            os.kill(-1, signal.SIGKILL)
        except ProcessLookupError:
            pass

    def feed():
        try:
            with process.stdin:
                process.stdin.write(stdin)
        except BrokenPipeError:
            pass

    outputs = {}

    def read(name, stream):
        with stream:
            outputs[name] = stream.read(MAX_OUTPUT + 1)
        if len(outputs[name]) > MAX_OUTPUT:
            abort("container output exceeds 2 MiB")

    threads = [
        threading.Thread(target=feed),
        threading.Thread(target=read, args=("stdout", process.stdout)),
        threading.Thread(target=read, args=("stderr", process.stderr)),
    ]
    for thread in threads:
        thread.start()
    deadline = threading.Timer(SECONDS, abort, ["command exceeded its 10 second deadline"])
    deadline.start()
    code = process.wait()
    deadline.cancel()
    stop_all()
    for thread in threads:
        thread.join()
    if problems:
        raise RuntimeError(problems[0])
    if code != 0:
        raise RuntimeError(f"exit status {code}: {outputs['stderr'][:4096].decode(errors='replace')}")
    return outputs


def extract(archive):
    if archive:
        run(["tar", "--extract", "--file=-", "--no-same-owner", "--no-same-permissions",
             "--directory=" + WORKSPACE], base64.b64decode(archive))


class Snapshot(io.BytesIO):
    """Limit both file data and tar overhead before sending a snapshot."""

    def write(self, data):
        if self.tell() + len(data) > MAX_ARCHIVE:
            raise ValueError("workspace exceeds archive byte limit")
        return super().write(data)


def snapshot():
    count = total = 0

    def check(entry):
        nonlocal count, total
        if entry.name == ".":
            return entry
        count += 1
        if count > MAX_FILES:
            raise ValueError("workspace exceeds 4096 entries")
        total += entry.size
        if entry.size > MAX_OUTPUT or total > MAX_SNAPSHOT:
            raise ValueError("workspace exceeds snapshot byte limits")
        return entry

    with Snapshot() as archive:
        with tarfile.open(fileobj=archive, mode="w") as tar:
            tar.add(WORKSPACE, arcname=".", filter=check)
        return base64.b64encode(archive.getvalue()).decode()


def perform(job):
    stop_all()
    os.chmod(WORKSPACE, 0o755)  # first, because the last job may have locked it
    clear(WORKSPACE)
    clear_temporary()
    extract(job["files"])
    if job["setup"]:
        run(["/bin/bash", "--noprofile", "--norc", "-e", "-s"], job["setup"].encode())
    result = {}
    if job["new_session"]:
        clear_temporary()
        os.makedirs(os.environ["HOME"])
    extract(job["submission"])
    if job["argv"]:
        outputs = run(job["argv"], job["stdin"].encode())
        result = {name: base64.b64encode(data).decode() for name, data in outputs.items()}
        with open(job["status"], encoding="ascii") as status:
            result["code"] = int(status.read())
    if job["snapshot"]:
        result["workspace"] = snapshot()
    return result


if ctypes.CDLL(None).prctl(PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0) != 0:
    sys.exit("cannot adopt orphaned processes")
for line in sys.stdin:
    try:
        answer = perform(json.loads(line))
    except Exception as problem:  # report it; the caller decides what fails
        answer = {"error": f"{type(problem).__name__}: {problem}"}
    print(json.dumps(answer), flush=True)
