# Deeply nested brackets crash sqlparse with a RecursionError, which callers do
# not expect from a parser (CVE-2024-4340).
# whichver: package = pypi:sqlparse
# whichver: advisory = GHSA-2m57-hf25-phgg
import sys

import sqlparse

assert str(sqlparse.parse("select 1")[0]) == "select 1"

RecursionError = getattr(__builtins__, "RecursionError", RuntimeError)
# Grouping takes long for deep input, so a lower limit has to do.
sys.setrecursionlimit(200)
try:
    for a, b in ("[]", "()"):
        list(sqlparse.parse(a * 220 + b * 220)[0].flatten())
except RecursionError as e:
    print("whichver: affected %s" % type(e).__name__)
except sqlparse.exceptions.SQLParseError as e:
    print("whichver: unaffected %s" % e)
else:
    print("whichver: unaffected it was parsed")
