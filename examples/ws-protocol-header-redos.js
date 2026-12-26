// Quadratic time in the ws server on spaces inside the Sec-WebSocket-Protocol
// header (CVE-2021-32640). It hands the server a made-up upgrade request.
// whichver: package = npm:ws
// whichver: advisory = GHSA-6fc8-4gx4-v693
// whichver: timeout = 60s

var Duplex = require('stream').Duplex;
var ws = require('ws');
var Server = ws.WebSocketServer || ws.Server;

// Calls done with the time it took and whether the server read the header.
function upgrade(protocol, done) {
  var read = false;
  var headers = {
    connection: 'Upgrade', upgrade: 'websocket', host: 'localhost',
    'sec-websocket-version': '13', 'sec-websocket-key': 'dGhlIHNhbXBsZSBub25jZQ=='
  };
  Object.defineProperty(headers, 'sec-websocket-protocol', {
    enumerable: true, get: function () { read = true; return protocol; }
  });
  var socket = new Duplex();
  socket._read = function () {};
  socket._write = function (data, encoding, next) { next(); };
  socket.setTimeout = socket.setNoDelay = socket.setKeepAlive = function () {};
  var server = new Server({ noServer: true });
  var t = Date.now();
  server.handleUpgrade({ method: 'GET', url: '/', headers: headers, httpVersion: '1.1' }, socket, Buffer.alloc(0), function () {});
  done(Date.now() - t, read);
}

upgrade('a, b', function (_, read) {
  if (!read) {
    console.log('whichver: absent the server does not look at the header');
    process.exit();
  }
  var worst = 0;
  for (var n = 5000; n <= 160000 && worst < 1000; n *= 2) {
    upgrade('b' + Array(n).join(' ') + 'x', function (t) { worst = Math.max(worst, t); });
  }
  console.log(worst >= 1000 ? 'whichver: affected ' + n / 2 + ' spaces take ' + worst + ' ms' : 'whichver: unaffected');
  process.exit();
});
