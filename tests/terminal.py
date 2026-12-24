"""A program run in a pseudo-terminal, as a person has it: keys are sent to it,
and what it draws is read without the escape sequences."""
import fcntl
import os
import pty
import re
import select
import signal
import struct
import subprocess
import termios
import time

ESCAPES = re.compile(r"\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[P_^][^\x1b]*\x1b\\|.)|[\r\x00-\x08\x0b-\x1f]")
# A prompt takes keys once it has been on the screen, untouched, for half a second.
ARMED = 0.8


class Terminal:
    def __init__(self, argv, cwd, env, rows=60, cols=200):
        self.master, slave = pty.openpty()
        self.rows, self.cols = rows, cols
        self.resize(slave, cols)
        self.process = subprocess.Popen(argv, cwd=cwd, env=dict(env, TERM="xterm", NO_COLOR="1"), stdin=slave, stdout=slave,
                                        stderr=slave, start_new_session=True)
        os.close(slave)
        self.raw = b""
        self.seen = 0  # where the next wait looks from, in the text

    def resize(self, fd, cols):
        fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", self.rows, cols, 0, 0))

    def repaint(self):
        """A screen is drawn as what changed since it was last drawn, so words may arrive in pieces. A new size has it
        drawn whole."""
        self.cols ^= 1
        self.resize(self.master, self.cols)
        self.process.send_signal(signal.SIGWINCH)

    @property
    def text(self):
        return ESCAPES.sub(" ", self.raw.decode("utf-8", "replace"))

    def read(self, wait):
        ready, _, _ = select.select([self.master], [], [], wait)
        if not ready:
            return False
        try:
            data = os.read(self.master, 65536)
        except OSError:
            data = b""
        self.raw += data
        return bool(data)

    def wait_for(self, words, timeout=60):
        """Read until the words are drawn, after what an earlier wait matched. Spacing is not compared."""
        pattern = re.compile(r"\s*".join(map(re.escape, words.split())))
        deadline = time.monotonic() + timeout
        repaint = time.monotonic() + 1
        while True:
            found = pattern.search(self.text, self.seen)
            if found:
                self.seen = found.end()
                return
            ended = not self.read(0.1) and self.process.poll() is not None
            if time.monotonic() > deadline or ended and not pattern.search(self.text, self.seen):
                raise AssertionError("never drew %r; the end of what was drawn:\n%s" % (words, self.text[-4000:]))
            if time.monotonic() > repaint and self.process.poll() is None:
                self.repaint()
                repaint = time.monotonic() + 1

    def send(self, keys, pause=0.1):
        os.write(self.master, keys.encode())
        deadline = time.monotonic() + pause
        while time.monotonic() < deadline:
            self.read(0.02)

    def pause(self, seconds=ARMED):
        deadline = time.monotonic() + seconds
        while time.monotonic() < deadline:
            self.read(0.05)

    def approve(self):
        self.pause()
        for key in ("a", "\r", "y"):
            self.send(key)

    def reject(self, reason):
        self.pause()
        self.send("r")
        self.send(reason, 0.3)
        self.send("\r")
        self.send("y")

    def answer(self, words):
        self.pause()
        self.send(words, 0.3)
        self.send("\r")

    def exit(self, timeout=60):
        """Wait for the program to end and return its exit code."""
        deadline = time.monotonic() + timeout
        while self.process.poll() is None:
            if time.monotonic() > deadline:
                raise AssertionError("still running:\n" + self.text[-4000:])
            self.read(0.1)
        while self.read(0.05):
            pass
        return self.process.returncode

    def close(self):
        if self.process.poll() is None:
            self.process.kill()  # the program this test started
            self.process.wait()
        os.close(self.master)
