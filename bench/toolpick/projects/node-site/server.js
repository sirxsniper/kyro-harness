const http = require("http");
const fs = require("fs");
const path = require("path");

const port = Number(process.env.PORT) || 5173;
const root = process.argv[2] || __dirname;

http.createServer((req, res) => {
  const file = req.url === "/" ? "index.html" : req.url.slice(1);
  fs.readFile(path.join(root, file), (err, body) => {
    if (err) {
      res.writeHead(404);
      res.end("not found");
      return;
    }
    res.writeHead(200);
    res.end(body);
  });
}).listen(port, () => console.log(`Listening on http://localhost:${port}`));
