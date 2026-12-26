# idna.encode() does work that grows with the square of the input's length for
# some characters (CVE-2024-3651). The fix in 3.7 was not enough, which later got
# its own advisory: GHSA-65pc-fj4g-8rjx (CVE-2026-45409). This counts executed lines instead of
# seconds, so that a busy machine does not change the answer.
# whichver: package = pypi:idna
# whichver: advisory = GHSA-jjg7-2v4v-x38h
import sys

import idna

assert idna.encode(u"b\u00fccher") == b"xn--bcher-kva"


def lines(text):
    count = [0]

    def trace(frame, event, arg):
        count[0] += event == "line"
        return trace

    sys.settrace(trace)
    try:
        idna.encode(text)
    except (idna.IDNAError, UnicodeError):
        pass
    finally:
        sys.settrace(None)
    return count[0]


# Four times the input: about 4 times the lines if linear, 16 if quadratic.
bad = []
for name, make in [
    ("arabic-indic digits", lambda n: u"\u0660" * n),
    ("katakana middle dots", lambda n: u"\u30fb" * n + u"\u6f22"),
]:
    short, long = lines(make(100)), lines(make(400))
    print("%s: %d lines for 100, %d for 400" % (name, short, long))
    if long > 8 * short:
        bad.append(name)
print("whichver: affected by %s" % " and ".join(bad) if bad else "whichver: unaffected")
