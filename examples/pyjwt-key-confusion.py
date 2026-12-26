# PyJWT must refuse a public key as an HMAC secret; otherwise anyone who knows
# the public key can sign tokens. It overlooked some OpenSSH key formats
# (CVE-2022-29217).
# whichver: package = pypi:pyjwt
# whichver: advisory = GHSA-ffqj-6fqr-9h24
import inspect
import sys

import jwt

KEYS = [
    "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIIL0hJwRxtDQTPKSg7jQdgQ1kQHxXb1Y0x9pLrs0lxu3",
    "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBI0hiCfd",
]

# There is nothing to confuse while PyJWT cannot verify with keys of this form.
if not hasattr(jwt, "algorithms") or "ecdsa-sha2-" not in inspect.getsource(jwt.algorithms):
    print("whichver: absent only PEM and ssh-rsa public keys are supported")
    sys.exit()


def forge(key):
    try:
        token = jwt.encode({"user": "admin"}, key, algorithm="HS256")
        return jwt.decode(token, key, algorithms=["HS256"])["user"] == "admin"
    except jwt.exceptions.InvalidKeyError:
        return False


bad = [k.split()[0] for k in KEYS if forge(k)]
print("whichver: affected accepts %s" % ", ".join(bad) if bad else "whichver: unaffected")
