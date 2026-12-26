// Quadratic or worse time in new semver.Range on a long run of spaces
// (CVE-2022-25883).
// whichver: package = npm:semver
// whichver: advisory = GHSA-c2qf-rxjj-qqgw
// whichver: timeout = 60s

var semver = require('semver');

function ms(range) {
  var t = Date.now();
  try { semver.validRange(range); } catch (e) {}
  return Date.now() - t;
}

if (!semver.validRange) {
  console.log('whichver: absent no ranges');
  process.exit();
}
// Three shapes, since the fix touched several expressions. Each one grows until
// it is slow, so that a cubic one cannot run forever.
var shapes = {
  'spaces between': function (n) { return '>=1.2.3' + Array(n).join(' ') + '<1.3.0'; },
  'spaces after an operator': function (n) { return '>' + Array(n).join(' ') + 'x'; },
  'spaces then junk': function (n) { return '1.2.3' + Array(n).join(' ') + '!'; }
};
for (var name in shapes) {
  for (var n = 1000; n <= 128000; n *= 2) {
    var t = ms(shapes[name](n));
    if (t > 1000) {
      console.log('whichver: affected ' + name + ': ' + n + ' characters take ' + t + ' ms');
      process.exit();
    }
  }
}
console.log('whichver: unaffected');
