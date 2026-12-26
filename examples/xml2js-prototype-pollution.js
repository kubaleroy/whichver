// An element named __proto__ replaces the prototype of the parsed object
// (CVE-2023-0842).
// whichver: package = npm:xml2js
// whichver: advisory = GHSA-776f-qx25-q3cc

var xml2js = require('xml2js');

function parse(xml, done) {
  var parser = new xml2js.Parser();
  parser.on('error', function () { done(); });
  parser.on('end', done);
  parser.parseString(xml);
}

parse('<root><a>b</a></root>', function (good) {
  if (!good) throw new Error('it does not parse');
  parse('<root><__proto__><polluted>yes</polluted></__proto__></root>', function (o) {
    o = o && (o.root || o); // the root element was left out before 0.2
    console.log(o && o.polluted ? 'whichver: affected polluted is ' + o.polluted : 'whichver: unaffected');
  });
});
