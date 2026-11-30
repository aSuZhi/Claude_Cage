// Package smoke fixtures own their service process and OS profile. Never attach
// to a running controller or hand a launch fragment to a shared browser.
import http from "node:http";
import { spawn } from "node:child_process";
import { createHmac } from "node:crypto";
import { readFile, lstat } from "node:fs/promises";
import { dirname, join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

export async function startFixtureController(binary, env, kind = "serve-desktop") {
  if (!env.CLAUDE_CAGE_CONFIG || !["serve", "serve-desktop"].includes(kind)) throw Error("Missing fixture configuration");
  const file = join(dirname(env.CLAUDE_CAGE_CONFIG), kind === "serve-desktop" ? "desktop-entry" : ".", "control.json");
  try { await lstat(file); throw Error("Fixture controller already exists"); }
  catch (e) { if (e.code !== "ENOENT") throw e; }
  const child = spawn(binary, [kind], { env, stdio: "ignore" });
  const stop = () => { if (child.exitCode === null && child.signalCode === null) child.kill(); };
  let failure;
  child.on("error", e => { failure = e; });
  process.once("exit", stop);
  child.once("close", () => process.off("exit", stop));
  try {
    let record;
    for (let i = 0; i < 150; i++) {
      if (failure || child.exitCode !== null || child.signalCode !== null) throw Error("Fixture service exited");
      try { record = JSON.parse(await readFile(file,"utf8")); break; }
      catch (e) { if (e.code !== "ENOENT") throw e; }
      await delay(100);
    }
    if (!record || record.pid !== child.pid || !Number.isInteger(record.port) || record.port < 1024 || record.port > 65535)
      throw Error("Not this fixture's service");
    const origin = "http://localhost:" + record.port;
    function request(path, body, extra = {}) {
      if (!path.startsWith("/") || path.startsWith("//")) throw Error("Invalid fixture route");
      return new Promise((resolve, reject) => {
        const req = http.request({ hostname:"127.0.0.1", port:record.port, path, agent:false,
          method:body === undefined ? "GET" : "POST", timeout:10000,
          headers:{Host:"localhost:"+record.port, Origin:origin, "Content-Type":"application/json", ...extra}
        }, res => {
          const chunks = [];
          res.on("data", chunk => chunks.push(chunk));
          res.on("error", reject);
          res.on("end", () => resolve({status:res.statusCode, headers:res.headers, json:()=>JSON.parse(Buffer.concat(chunks))}));
        });
        req.on("error", reject); req.on("timeout", () => req.destroy(Error("Fixture request timed out")));
        req.end(body === undefined ? undefined : JSON.stringify(body));
      });
    }
    const launch = await request("/api/launch", { token:record.token });
    if (launch.status !== 200) throw Error("Fixture launch denied");
    const entry = new URL((await launch.json()).url);
    if (entry.origin !== origin || !/^#[a-f0-9]{64}$/.test(entry.hash)) throw Error("Invalid fixture ticket");
    const ticket = entry.hash.slice(1);
    const proof = createHmac("sha256",record.token).update("cage/private-session/v1\x00controller\x00" + ticket).digest("hex");
    const res = await request("/api/session", {token:ticket}, {"X-Cage-Session-Audience":"controller", "X-Cage-Session-Proof":proof});
    const cookie = res.headers["set-cookie"]?.[0]?.split(";")[0];
    if (res.status !== 200 || !cookie?.startsWith("cage_session_"+record.port+"=")) throw Error("Fixture authentication failed");
    return { origin, cookie, pid:child.pid, request };
  } catch (e) { stop(); throw e; }
}
