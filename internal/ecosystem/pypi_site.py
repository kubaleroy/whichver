# Puts the installed packages on sys.path the way a site-packages directory is,
# .pth files included, and ahead of what the image brings along.
import os
import site
import sys

for _dir in os.environ.get("WHICHVER_SITES", "/work/site-packages").split(os.pathsep):
    _old = list(sys.path)
    site.addsitedir(_dir)
    _new = [p for p in sys.path if p not in _old]
    _rest = [p for p in sys.path if p in _old]
    _at = min([i for i, p in enumerate(_rest) if p.endswith("site-packages") and p != "/work/site-packages"] or [len(_rest)])
    sys.path[:] = _rest[:_at] + _new + _rest[_at:]

if os.environ.get("WHICHVER_LENIENT"):
    # Second try of a build: setup.py asked for something that is not there,
    # often needlessly (documentation tools, a setuptools bootstrap).
    try:
        import types

        import setuptools.dist

        setuptools.dist.Distribution.fetch_build_eggs = lambda self, requires: []
        for _name in ("ez_setup", "distribute_setup"):
            _mod = types.ModuleType(_name)
            _mod.use_setuptools = lambda *a, **k: None
            sys.modules[_name] = _mod
    except Exception:
        pass
