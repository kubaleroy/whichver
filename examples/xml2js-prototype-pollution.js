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

function proto(o) { return o && Object.getPrototypeOf(o); }

parse('<root><a>b</a></root>', function (good) {
  if (!good) throw new Error('it does not parse');
  var normal = [Object.prototype, null, undefined];
  var bad;
  // As the root and below it. The root element was left out before 0.2.
  parse('<__proto__><name>Bob</name></__proto__>', function (o) {
    if (normal.indexOf(proto(o)) < 0) bad = 'root element';
    parse('<root><__proto__><name>Bob</name></__proto__></root>', function (o) {
      if (normal.indexOf(proto(o && (o.root || o))) < 0) bad = 'element below the root';
      console.log(bad ? 'whichver: affected by a ' + bad : 'whichver: unaffected');
    });
  });
});
