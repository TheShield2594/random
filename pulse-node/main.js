// Settings and startup. The variables are the same as the Blood version's.
import { isIPv4 } from "node:net";
import { createApp } from "./app.js";
import { zoneOffset } from "./days.js";
import { openStore } from "./store.js";

function stop(message) {
  console.error(`pulse: ${message}`);
  process.exit(1);
}

const env = (name, fallback) => process.env[name] || fallback;
const host = env("PULSE_HOST", "127.0.0.1");
const port = Number(env("PULSE_PORT", "4747"));
const password = env("PULSE_PASSWORD", "");
const path = env("PULSE_DB", "pulse.db");

if (!isIPv4(host)) stop(`PULSE_HOST=${host} isn't an IPv4 address.`);
if (!Number.isInteger(port) || port < 1 || port > 65_535) stop(`PULSE_PORT=${process.env.PULSE_PORT} isn't a port.`);
if (password && password.length < 8) stop("PULSE_PASSWORD needs at least 8 characters.");
if (!password && !host.startsWith("127.") && process.env.PULSE_OPEN !== "1") {
  stop(`Listening on ${host} lets other machines in. Set PULSE_PASSWORD, or PULSE_OPEN=1 if something else guards it.`);
}

let offset, store;
try {
  offset = zoneOffset(env("TZ", "UTC"));
} catch {
  stop(`TZ=${process.env.TZ} isn't a time zone Node knows. Use a name such as Europe/Paris.`);
}
try {
  store = openStore(path);
} catch (e) {
  stop(`couldn't open the database: ${e.message}`);
}

const server = createApp({ store, offset, password });
server.on("error", (e) => stop(`couldn't listen on that address and port: ${e.code}`));
server.listen(port, host, () => console.error(`Pulse is at http://${host}:${port}, keeping its data in ${path}`));
for (const signal of ["SIGTERM", "SIGINT"]) {
  process.on(signal, () => {
    server.close(() => store.close());
    server.closeIdleConnections();
  });
}
