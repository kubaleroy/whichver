package ecosystem

import "testing"

func TestE2EPyPI(t *testing.T) {
	const ok = "\nprint('whichver: unaffected')\n"
	for _, c := range []e2eCase{
		{pkg: "requests", min: 95, script: "import requests; requests.get"},
		{pkg: "jinja2", min: 95, script: "import jinja2; assert jinja2.Template('a{{ x }}').render(x=1) == 'a1'"},
		{pkg: "pyyaml", min: 95, script: "import yaml; assert yaml.safe_load('a: [1]') == {'a': [1]}"},
		{pkg: "markdown2", min: 95, script: "import markdown2; assert 'em' in markdown2.markdown('*a*')"},
		{pkg: "pillow", sample: 24, min: 80, script: "from PIL import Image; import PIL._imaging; assert Image.new('RGB', (2, 2)).resize((1, 1)).size == (1, 1)"},
		{pkg: "flask", sample: 12, min: 80, script: "import flask; flask.Flask('x')"},
		{pkg: "django", sample: 12, min: 80, script: "import django; from django.utils import html; html.escape('<')"},
	} {
		c.main, c.script = "poc.py", c.script+ok
		t.Run(c.pkg, func(t *testing.T) { e2eSweep(t, pypi{}, c) })
	}
}
