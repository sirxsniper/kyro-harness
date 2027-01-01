const fs = require("fs");
fs.mkdirSync("dist", { recursive: true });
for (const f of ["index.html", "style.css"]) fs.copyFileSync(f, "dist/" + f);
console.log("built dist/");
