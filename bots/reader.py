"""The natural voices, in a process of their own: while they are ready to speak they take almost a gigabyte, and when they go
the computer has it back. It reads requests from its input, one on each line, and answers with sound."""
import ctypes
import io
import json
import os
import signal
import struct
import sys
import urllib.request
import wave

NEEDS = 1100 << 20  # bytes free before it begins


def free() -> int:
    with open("/proc/meminfo") as f:
        return next((int(line.split()[1]) << 10 for line in f if line.startswith("MemAvailable")), NEEDS)


def room() -> bool:
    """Is there enough memory? The container may have less of it than the computer."""
    try:
        with open("/sys/fs/cgroup/memory.max") as most, open("/sys/fs/cgroup/memory.current") as now:
            limit = most.read().strip()
            if limit != "max" and int(limit) - int(now.read()) < NEEDS:
                return False
    except (OSError, ValueError):
        pass
    return free() >= NEEDS


def main() -> None:
    out = sys.stdout.buffer
    sys.stdout = sys.stderr  # a library that prints something must not end up in the sound
    voice, where = None, ""
    late = []  # something in it: somebody else is waiting, see Reader.hurry
    signal.signal(signal.SIGURG, lambda *_: late.append(1))

    def get(name: str) -> bytes:
        with urllib.request.urlopen(where + name, timeout=60) as r:
            return r.read()

    for line in sys.stdin:
        job = json.loads(line)
        where = job["voice"]
        try:
            if voice is None:
                if not room():
                    raise MemoryError
                from care import careful
                from natural import Natural

                voice = Natural(get)
                ctypes.CDLL(None).malloc_trim(0)  # the files it was made from are not needed any more
            x = None
            if job.get("text"):
                how = (job["text"], job["lang"], job["name"], job["speed"], job.get("tone", ""))
                if job.get("hurry"):
                    late.append(1)
                x = careful(voice, *how, within=job.get("within") or 100, enough=lambda: bool(late)) if job.get("care") else voice.read(*how)
            data = io.BytesIO()
            if x is not None:
                with wave.open(data, "wb") as w:
                    w.setnchannels(1)
                    w.setsampwidth(2)
                    w.setframerate(44100)
                    w.writeframes((x.clip(-1, 1) * 32767).astype("<i2").tobytes())
            good, answer = 1, data.getvalue()
        except MemoryError:
            good, answer = 0, b"memory"
        except Exception as e:
            good, answer = 0, f"{type(e).__name__}: {e}"[:200].encode()
        late.clear()  # before the answer: who comes after it is for the next one
        out.write(struct.pack("<BI", good, len(answer)) + answer)
        out.flush()


if __name__ == "__main__":
    os.nice(10)  # the radio first
    main()
