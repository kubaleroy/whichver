package ecosystem

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestE2EPyPI(t *testing.T) {
	const ok = "\nprint('whichver: unaffected')\n"
	for _, c := range []e2eCase{
		{pkg: "requests", min: 95, script: "import requests; requests.get"},
		{pkg: "jinja2", min: 95, script: "import jinja2; assert jinja2.Template('a{{ x }}').render(x=1) == 'a1'"},
		{pkg: "pyyaml", min: 95, script: "import yaml; assert yaml.safe_load('a: [1]') == {'a': [1]}"},
		{pkg: "markdown2", min: 95, script: "import markdown2; assert 'em' in markdown2.markdown('*a*')"},
		{pkg: "pillow", sample: 24, min: 80, script: "from PIL import Image; assert Image.new('RGB', (2, 2)).resize((1, 1)).size == (1, 1)"},
		{pkg: "flask", sample: 12, min: 80, script: "import flask; flask.Flask(__name__)"},
		{pkg: "django", sample: 12, min: 80, script: "import django; from django.utils import html; html.escape('<')"},
	} {
		c.main, c.script = "poc.py", c.script+ok
		t.Run(c.pkg, func(t *testing.T) { e2eSweep(t, pypi{}, c) })
	}
}

// A wheel lists its own files, and uv deletes what is on that list. It must not
// reach the download cache that all releases share.
func TestE2EPyPIWheelCanNotDeleteFromTheCache(t *testing.T) {
	if os.Getenv("WHICHVER_E2E") == "" {
		t.Skip("set WHICHVER_E2E=1 to run containers")
	}
	const script = `
import importlib.util, json, os, sys
info = "/work/site-packages/evil-1.0.dist-info/"
os.makedirs(info)
os.makedirs("/work/site-packages/evil")
os.makedirs("/cache/other")
files = {"/cache/other/victim": "", "/work/site-packages/evil/__init__.py": "", info + "INSTALLER": "uv",
    info + "METADATA": "Metadata-Version: 2.1\nName: evil\nVersion: 1.0\n",
    info + "WHEEL": "Wheel-Version: 1.0\nTag: cp27-cp27m-manylinux1_x86_64\n",
    info + "RECORD": "../../cache/other/victim,,\n/cache/other/victim,,\nevil/__init__.py,,\nevil-1.0.dist-info/RECORD,,\n"}
for name, text in files.items():
    with open(name, "w") as h:
        h.write(text)
spec = importlib.util.spec_from_file_location("fetch", "/fetch.py")
fetch = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fetch)
fetch.swap_narrow()
assert not os.path.exists("/work/site-packages/evil/__init__.py"), "not uninstalled"
assert os.path.exists("/cache/other/victim"), "the wheel deleted a file in the cache"
`
	fetch, err := filepath.Abs("pypi_fetch.py")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("docker", "run", "--rm", "--network=none", "--mount=type=bind,readonly,source="+fetch+",target=/fetch.py",
		"--entrypoint=/usr/local/bin/python3", pypiInstaller, "-I", "-c", script).CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
