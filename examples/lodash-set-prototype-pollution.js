// Prototype pollution through the path functions of lodash (CVE-2020-8203).
// The advisory names six of them, added in different releases, so each is tried.
// whichver: package = npm:lodash
// whichver: advisory = GHSA-p6mc-m468-83gw

var _ = require('lodash');

var tries = {
  zipObjectDeep: function (path) { _.zipObjectDeep([path], ['yes']); },
  set: function (path) { _.set({}, path, 'yes'); },
  setWith: function (path) { _.setWith({}, path, 'yes', Object); },
  update: function (path) { _.update({}, path, function () { return 'yes'; }); },
  updateWith: function (path) { _.updateWith({}, path, function () { return 'yes'; }, Object); },
  // The path has to exist for pick, as it does on every object.
  pick: function (path) { if (path === '__proto__.polluted') _.pick({}, path); }
};

var there = 0;
var bad = [];
Object.keys(tries).forEach(function (name) {
  if (!_[name]) return;
  if (name !== 'pick') there++;
  ['__proto__.polluted', 'constructor.prototype.polluted'].forEach(function (path) {
    try { tries[name](path); } catch (e) {}
    if (({}).polluted) {
      delete Object.prototype.polluted;
      bad.push(name + ' ' + path);
    }
  });
});

if (bad.length) console.log('whichver: affected ' + bad.join(', '));
else if (!there) console.log('whichver: absent no function that sets a path');
else console.log('whichver: unaffected');
