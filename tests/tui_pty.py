#!/usr/bin/env python3
"""Exercise the built WOK executable without accessing real workstation data."""

import errno
import fcntl
import json
import os
from pathlib import Path
import pty
import select
import signal
import struct
import sys
import tempfile
import termios
import time


class Session:
    def __init__(self, binary, config, env):
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.execve(binary, [binary, "--config", str(config), "tui"], env)
        self.output = bytearray()
        self.resize(100, 24)

    def resize(self, columns, rows):
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", rows, columns, 0, 0))
        os.kill(self.pid, signal.SIGWINCH)

    def read(self, timeout=0.1):
        if select.select([self.fd], [], [], timeout)[0]:
            try:
                self.output.extend(os.read(self.fd, 65536))
            except OSError as error:
                if error.errno != errno.EIO:
                    raise

    def expect(self, text, timeout=8):
        end = time.monotonic() + timeout
        while time.monotonic() < end:
            if text.encode() in self.output:
                self.output.clear()
                return
            self.read()
        raise AssertionError(f"Timed out waiting for {text!r}; terminal tail: {self.output[-400:]!r}")

    def send(self, keys):
        self.output.clear()
        os.write(self.fd, keys.encode())
        if keys == "\x1b":
            time.sleep(0.1)
            self.read()

    def view(self, name):
        self.send(":" + name + "\r")
        self.expect(name.upper())

    def finish(self):
        deadline = time.monotonic() + 8
        while time.monotonic() < deadline:
            self.read()
            pid, status = os.waitpid(self.pid, os.WNOHANG)
            if pid:
                flags = termios.tcgetattr(self.fd)[3]
                assert flags & termios.ICANON and flags & termios.ECHO, "Terminal not restored"
                os.close(self.fd)
                self.pid = None
                return os.waitstatus_to_exitcode(status)
        raise AssertionError("TUI did not exit")

    def cleanup(self):
        if self.pid:
            os.kill(self.pid, signal.SIGTERM)
            self.finish()


def main():
    binary = str(Path(sys.argv[1] if len(sys.argv) > 1 else "./wok").resolve())
    with tempfile.TemporaryDirectory(prefix="wok-pty-") as temporary:
        root = Path(temporary)
        config, bin_dir = root / "config", root / "bin"
        config.mkdir()
        bin_dir.mkdir()
        (config / "resources.yaml").write_text(
            "apiVersion: config.wachter.sh/v1alpha1\nkind: Aliases\nmetadata: {name: test}\n"
            "spec: {alias_probe: 'echo probe'}\n---\n"
            "apiVersion: config.wachter.sh/v1alpha1\nkind: Shell\nmetadata: {name: test}\n"
            "spec: {fzf: true}\n---\n"
            "apiVersion: config.wachter.sh/v1alpha1\nkind: Tools\nmetadata: {name: test}\n"
            "spec: {scope: user, items: [tool-probe]}\n---\n"
            "apiVersion: config.wachter.sh/v1alpha1\nkind: Vault\nmetadata: {name: test}\n"
            f"spec: {{encryptedDir: {json.dumps(str(root / 'enc'))}, "
            f"mountDir: {json.dumps(str(root / 'mount'))}}}\n"
        )
        tools = {
            "uniget": '#!/bin/sh\nif [ -f "$WOK_PTY_SLOW" ]; then exec sleep 10; fi\n'
            'case "$*" in *--user=false*) printf \'[{"name":"tool-probe","installed_version":"1.0"}]\' ;; '
            '*) printf "[]" ;; esac\n',
            "crontab": "#!/bin/sh\nexit 0\n",
            "sudo": "#!/bin/sh\nprintf 'authorization probe\\n'\nexec sleep 10\n",
        }
        for name, script in tools.items():
            path = bin_dir / name
            path.write_text(script)
            path.chmod(0o700)
        slow = root / "slow"
        env = dict(os.environ, PATH=str(bin_dir) + ":" + os.environ["PATH"],
                   TERM="xterm-256color", NO_COLOR="1", XDG_STATE_HOME=str(root / "state"),
                   XDG_CACHE_HOME=str(root / "cache"), WOK_PTY_SLOW=str(slow))
        session = Session(binary, config, env)
        try:
            session.expect("OVERVIEW")
            for name in ("tools", "shell", "aliases", "vault", "secrets", "changes", "activity"):
                session.view(name)
            session.view("aliases")
            session.send("/no-match\r")
            session.expect("No entries.")
            session.send("\x1b")
            session.expect("alias_probe")
            session.send("\r")
            session.expect("echo probe")
            session.send("\x1b")
            session.send("?")
            session.expect("cycle resource views")
            session.send("\x1b")
            session.resize(32, 10)
            time.sleep(0.1)
            session.resize(100, 24)
            session.view("vault")
            session.send("l")
            session.expect("Confirm vault lock?")
            session.send("\x1b")
            session.expect("Cancelled.")
            session.send("d")
            session.expect("Press Enter to return")
            session.send("\r")
            session.expect("Failed:")
            session.send("\x1b")
            slow.touch()
            session.view("tools")
            session.send("\x03")
            session.expect("cancelled;")
            slow.unlink()
            session.send("r")
            session.expect("tool-probe")
            session.send("S")
            session.expect("authorization probe")
            session.send("\x03")
            session.expect("Press Enter to return")
            session.send("\r")
            session.expect("Failed:")
            session.send("\x1b")
            session.send("qq")
            assert session.finish() == 0, "Normal exit failed"
        finally:
            session.cleanup()
        session = Session(binary, config, env)
        try:
            session.expect("OVERVIEW")
            session.view("vault")
            session.send("d")
            session.expect("Press Enter to return")
            os.kill(session.pid, signal.SIGTERM)
            session.finish()
        finally:
            session.cleanup()
    print("PTY passed: all views, filtering, details/help, resize, confirmation cancellation,")
    print("delegated failure, async cancellation, normal/SIGTERM exit and terminal restoration.")


if __name__ == "__main__":
    main()
