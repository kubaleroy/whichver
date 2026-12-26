// Code injection through the "variable" option of _.template (CVE-2021-23337).
// The option ends up in the source of a function without a check. The code
// injected here only sets a marker.
// whichver: package = npm:lodash
// whichver: advisory = GHSA-35jh-r3h4-6jhm

var _ = require('lodash');

// Before 3.0 the options were the third argument, after the data.
var optionsLast = parseInt(_.VERSION || '0', 10) < 3;
function render(text, options, data) {
  return (optionsLast ? _.template(text, null, options) : _.template(text, options))(data);
}

var works = false;
try { works = render('<%= it.x %>', { variable: 'it' }, { x: 'ok' }) === 'ok'; } catch (e) {}
// The first releases repeat the name in several places of the source. This one is
// valid in all of them: a parameter pattern with a default value.
try { render('<% 1 %>', { variable: '[a = (globalThis.injected = true)]' }, []); } catch (e) {}

if (globalThis.injected) console.log('whichver: affected code in the variable name ran');
else if (!works) console.log('whichver: absent no variable option');
else console.log('whichver: unaffected');
