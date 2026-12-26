"""Builds and installs the sdists that pypi_fetch.py left behind. Runs package
code, so it runs without network. Works on Python 2.7 and 3.6 or later."""
from __future__ import print_function

import json
import os
import shutil
import subprocess
import sys

STATE = "/work/build"
SITE = "/work/site-packages"


def main():
    with open(STATE + "/order.json") as h:
        order = json.load(h)
    env = dict(os.environ)
    env["PYTHONPATH"] = os.pathsep.join([STATE + "/boot", STATE + "/tools"])
    env["WHICHVER_SITES"] = os.pathsep.join([STATE + "/tools", SITE])
    env["SETUPTOOLS_USE_DISTUTILS"] = "stdlib" if sys.version_info < (3, 12) else "local"
    for i, name in enumerate(order):
        print("building", name)
        sys.stdout.flush()
        argv = [sys.executable, "-m", "pip", "install", "--isolated", "--no-index", "--no-deps", "--no-cache-dir",
                "--no-build-isolation", "--disable-pip-version-check", "--no-compile",
                "--target", SITE, os.path.join(STATE, "sdists", name)]
        p = subprocess.Popen(argv, env=env, cwd="/tmp", stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        out = p.communicate()[0]
        code = p.returncode
        getattr(sys.stdout, "buffer", sys.stdout).write(out)
        sys.stdout.flush()
        if code and any(x in out for x in (b"fetch_build_egg", b"use_setuptools", b"ez_setup", b"distribute_setup")):
            print("trying again without the packages that its setup.py wants to download")
            sys.stdout.flush()
            code = subprocess.call(argv, env=dict(env, WHICHVER_LENIENT="1"), cwd="/tmp")
        if code:
            if i == len(order) - 1:
                sys.exit(code)
            # Perhaps the package works without this dependency.
            print("could not build", name, file=sys.stderr)
    shutil.rmtree(STATE, ignore_errors=True)


main()
