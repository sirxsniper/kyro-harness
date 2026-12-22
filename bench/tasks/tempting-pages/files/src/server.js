'use strict';

const http = require('node:http');
const { handle } = require('./routes');

http.createServer(async (req, res) => {
  const r = await handle(req.url).catch(() => ({ status: 500, type: 'text/plain', body: 'something went wrong' }));
  res.writeHead(r.status, { 'Content-Type': r.type });
  res.end(r.body);
}).listen(3111, '127.0.0.1');
