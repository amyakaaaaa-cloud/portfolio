// PROTOTYPE: node prototype/admin/serve.mjs, then open http://localhost:4174
import {createServer} from "node:http";
import {readFile} from "node:fs/promises";
createServer(async (_, res) => res.setHeader("Content-Type", "text/html; charset=utf-8").end(await readFile(new URL("index.html", import.meta.url)))).listen(4174, "127.0.0.1");
