// « Rechercher sur le réseau » on the Pointeuses ZKTeco page. A real /24 scan
// cannot be staged here, so the e2e build reads PAIEMAROC_E2E_DISCOVER_HOSTS
// (e2e_hooks_on.go; release builds always scan the local networks) and the
// scan targets a fake ZKTeco terminal served by this spec over TCP.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "node:net";
import { ADMIN, closeBrowser, firstRunWizard, startInstance, withShots } from "../lib/harness.mjs";

const SERIAL = "E2E-ZK-0001";
const MODEL = "SpeedFace-V5L";

const CMD_CONNECT = 1000;
const CMD_EXIT = 1001;
const CMD_OPTIONS_READ = 11;
const CMD_ACK_OK = 2000;

/** One ZKTeco TCP frame: 0x5050 0x7d82 magic, length, 8-byte command header, payload. */
function zkFrame(command, sessionID, replyID, payload = Buffer.alloc(0)) {
  const frame = Buffer.alloc(16 + payload.length);
  frame.writeUInt16LE(0x5050, 0);
  frame.writeUInt16LE(0x7d82, 2);
  frame.writeUInt32LE(8 + payload.length, 4);
  frame.writeUInt16LE(command, 8);
  frame.writeUInt16LE(0, 10); // checksum: not verified by the client
  frame.writeUInt16LE(sessionID, 12);
  frame.writeUInt16LE(replyID, 14);
  payload.copy(frame, 16);
  return frame;
}

/** Fake standalone terminal: connect, options read (~SerialNumber, ~DeviceName), exit. */
function fakeTerminal() {
  const seen = [];
  const server = createServer((socket) => {
    let buffered = Buffer.alloc(0);
    socket.on("error", () => {});
    socket.on("data", (chunk) => {
      buffered = Buffer.concat([buffered, chunk]);
      while (buffered.length >= 16) {
        const length = buffered.readUInt32LE(4);
        if (buffered.length < 8 + length) return;
        const command = buffered.readUInt16LE(8);
        const replyID = buffered.readUInt16LE(14);
        const payload = buffered.subarray(16, 8 + length);
        buffered = buffered.subarray(8 + length);
        seen.push(command);
        if (command === CMD_OPTIONS_READ) {
          const name = payload.toString("latin1").replace(/\0.*$/s, "");
          const value = name === "~SerialNumber" ? SERIAL : name === "~DeviceName" ? MODEL : "";
          socket.write(zkFrame(CMD_ACK_OK, 0x1234, replyID, Buffer.from(`${name}=${value}\0`, "latin1")));
        } else {
          socket.write(zkFrame(CMD_ACK_OK, 0x1234, replyID));
          if (command === CMD_EXIT) socket.end();
        }
      }
    });
  });
  server.unref(); // never what keeps the spec process alive
  return new Promise((resolve) => server.listen(0, "127.0.0.1", () => resolve({ server, seen, port: server.address().port })));
}

let app;
let ui;
let terminal;

describe("pointeuses: search the network for ZKTeco terminals", () => {
  before(async () => {
    terminal = await fakeTerminal();
    app = await startInstance("pointeuse-discover", {
      env: { PAIEMAROC_E2E_DISCOVER_HOSTS: `127.0.0.1:${terminal.port}` },
    });
    ui = await app.open();
    await ui.ready();
    await firstRunWizard(ui.page, ADMIN);
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    ui.errors(); // setup noise is not under test
  });
  after(async () => {
    // The fake terminal goes first: a listening server would keep this spec's process alive.
    terminal?.server.close();
    try {
      await app?.stop();
    } finally {
      await closeBrowser();
    }
  });

  it("the binding finds the fake terminal with its serial number and model", withShots("discover-api", async () => {
    const found = await ui.call("DiscoverAttendanceDevices");
    assert.deepEqual(found, [{ host: "127.0.0.1", port: terminal.port, serialNumber: SERIAL, model: MODEL, locked: false }]);
    assert.deepEqual(terminal.seen.slice(0, 4), [CMD_CONNECT, CMD_OPTIONS_READ, CMD_OPTIONS_READ, CMD_EXIT]);
  }));

  it("« Rechercher sur le réseau » lists it, fills the form, and marks it « Déjà ajoutée » once saved", withShots("discover-ui", async () => {
    const { page } = ui;
    const address = `127.0.0.1:${terminal.port}`;
    await ui.nav("Pointeuses ZKTeco");
    const panel = page.locator("section.device-list");
    const search = panel.getByRole("button", { name: "Rechercher sur le réseau" });
    await search.waitFor();
    const before = await search.boundingBox();
    await search.click();
    await panel.getByText("Trouvées sur le réseau (1)").waitFor();
    const afterBox = await search.boundingBox();
    assert.equal(Math.round(afterBox.width), Math.round(before.width), "le bouton garde sa largeur");
    assert.equal(await search.evaluate((el) => getComputedStyle(el).whiteSpace), "nowrap");

    const row = panel.locator(".discovered-devices button", { hasText: address });
    await row.getByText(`${MODEL} · ${SERIAL}`).waitFor();
    await row.getByText("À ajouter").waitFor();
    await row.click();

    const form = page.locator("form.device-form");
    await form.getByRole("heading", { name: "Nouvelle pointeuse" }).waitFor();
    assert.equal(await form.getByLabel("Nom", { exact: true }).inputValue(), MODEL);
    assert.equal(await form.getByLabel("Modèle", { exact: true }).inputValue(), MODEL);
    assert.equal(await form.getByLabel("Adresse IP / hôte").inputValue(), "127.0.0.1");
    assert.equal(await form.getByLabel("Port", { exact: true }).inputValue(), String(terminal.port));
    assert.equal((await ui.call("ListAttendanceDevices")).length, 0, "rien n’est enregistré avant « Enregistrer »");

    await form.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await page.locator(".statusbar strong", { hasText: `${MODEL} enregistrée` }).waitFor();
    const saved = await ui.call("ListAttendanceDevices");
    assert.equal(saved.length, 1);
    assert.equal(saved[0].host, "127.0.0.1");
    assert.equal(saved[0].port, terminal.port);
    assert.equal(saved[0].serialNumber, SERIAL);
    assert.equal(saved[0].protocol, "standalone");
    assert.equal(saved[0].transport, "lan");

    await search.click();
    await panel.locator(".discovered-devices button", { hasText: address }).getByText("Déjà ajoutée").waitFor();
    assert.equal(await panel.locator(".discovered-devices button", { hasText: address }).isDisabled(), true);
    assert.deepEqual(ui.errors(), []);
  }));
});
