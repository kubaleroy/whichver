# idna.encode() takes time that grows with the square of the input's length for
# some characters (CVE-2024-3651). A domain label has at most 63 bytes, so long
# input can be refused at once.
# whichver: package = pypi:idna
# whichver: advisory = GHSA-jjg7-2v4v-x38h
import time

import idna

assert idna.encode(u"b\u00fccher") == b"xn--bcher-kva"


def seconds(n):
    start = time.time()
    try:
        idna.encode(u"\u0660" * n)
    except (idna.IDNAError, UnicodeError):
        pass
    return time.time() - start


n = 500
while seconds(n) < 0.2 and n < 32000:
    n *= 2
short, long = seconds(n), seconds(2 * n)
print("%d characters: %.2f s, %d characters: %.2f s" % (n, short, 2 * n, long))
print("whichver: affected" if long > 0.5 and long > 3 * short else "whichver: unaffected")
