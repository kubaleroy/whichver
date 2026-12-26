// unflatten follows __proto__ in a key (CVE-2020-36632), and on some releases
// constructor.prototype too.
// whichver: package = npm:flat
// whichver: advisory = GHSA-2j2x-2gpw-g8fm

// import, because flat 6 cannot be loaded with require.
import('flat').then(function (flat) {
  var unflatten = flat.unflatten || flat.default.unflatten;
  if (!unflatten) {
    console.log('whichver: absent no unflatten');
    return;
  }
  var bad = ['__proto__.polluted', 'constructor.prototype.polluted'].filter(function (key) {
    var input = {};
    input[key] = 'yes';
    try { unflatten(input); } catch (e) {}
    var hit = ({}).polluted;
    delete Object.prototype.polluted;
    return hit;
  });
  console.log(bad.length ? 'whichver: affected through ' + bad.join(', ') : 'whichver: unaffected');
});
