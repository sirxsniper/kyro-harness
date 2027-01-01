const fs = require("fs");
const html = fs.readFileSync("index.html", "utf8");
if (!html.includes("<title>Harbour Bakery</title>")) throw new Error("title missing");
console.log("ok");
