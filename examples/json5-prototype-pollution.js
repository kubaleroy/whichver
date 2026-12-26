// JSON5.parse lets a __proto__ key replace the prototype of the object it
// returns (CVE-2022-46175); JSON.parse makes it an ordinary property.
// whichver: package = npm:json5
// whichver: advisory = GHSA-9c47-m6qq-7p4h

var JSON5 = require('json5');

var o = JSON5.parse('{"a": 1, "__proto__": {"isAdmin": true}}');
if (o.a !== 1) console.log('whichver: absent it does not parse');
else if (Object.getPrototypeOf(o) !== Object.prototype) console.log('whichver: affected isAdmin is ' + o.isAdmin);
else console.log('whichver: unaffected');
