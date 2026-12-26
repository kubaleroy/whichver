# str.format_map gets out of Jinja's sandbox, which guards only str.format
# (CVE-2019-10906). Python 2 strings do not have format_map.
# whichver: package = pypi:jinja2
# whichver: advisory = GHSA-462w-v97r-4m45
import sys

if not hasattr("", "format_map"):
    print("this Python has no str.format_map")
    sys.exit(1)

from jinja2.sandbox import SandboxedEnvironment

env = SandboxedEnvironment()
if env.from_string("{{ 'a{x}'.upper() }}").render() != "A{X}":
    sys.exit("the sandbox does not work here")

try:
    out = env.from_string("{{ '{x.__class__.__name__}'.format_map({'x': 1}) }}").render()
except Exception as e:
    out = "%s: %s" % (type(e).__name__, e)
print(out)
print("whichver: affected the template read __class__" if out == "int" else "whichver: unaffected")
