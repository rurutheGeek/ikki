// Passkeys: turns the server's options into what the browser wants, and the
// device's answer back into JSON.
(() => {
  if (!window.PublicKeyCredential) return;
  const dec = (s) => Uint8Array.from(atob(s.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
  const enc = (b) => btoa(String.fromCharCode(...new Uint8Array(b))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const ids = (list) => (list || []).map((c) => ({ ...c, id: dec(c.id) }));
  const send = async (url, body, type) => {
    const res = await fetch(url, { method: "POST", body, headers: type ? { "Content-Type": type } : {} });
    const data = await res.json().catch(() => ({}));
    if (!res.ok || res.redirected) throw new Error(data.error || "");
    return data;
  };
  const answer = (cred) => {
    const r = cred.response;
    const response = { clientDataJSON: enc(r.clientDataJSON) };
    if (r.attestationObject) {
      response.attestationObject = enc(r.attestationObject);
      response.transports = r.getTransports ? r.getTransports() : [];
    } else {
      response.authenticatorData = enc(r.authenticatorData);
      response.signature = enc(r.signature);
      response.userHandle = r.userHandle ? enc(r.userHandle) : "";
    }
    return JSON.stringify({ id: cred.id, rawId: enc(cred.rawId), type: cred.type, response,
      clientExtensionResults: cred.getClientExtensionResults(), authenticatorAttachment: cred.authenticatorAttachment || undefined });
  };
  const run = async (button, work) => {
    const box = document.querySelector("[data-passkey-error]");
    box.hidden = true;
    button.disabled = true;
    try {
      location.assign((await work()).next);
    } catch (e) {
      // closing the device's dialog is not an error worth a message
      if (e.name !== "NotAllowedError" && e.name !== "AbortError") {
        box.textContent = e.name === "InvalidStateError" ? box.dataset.exists : e.message || box.dataset.failed;
        box.hidden = false;
      }
      button.disabled = false;
    }
  };

  const login = document.querySelector("[data-passkey-login]");
  if (login) {
    login.hidden = false;
    login.addEventListener("click", () => run(login, async () => {
      const { publicKey } = await send("/auth/passkey");
      publicKey.challenge = dec(publicKey.challenge);
      publicKey.allowCredentials = ids(publicKey.allowCredentials);
      const cred = await navigator.credentials.get({ publicKey });
      return send("/auth/passkey/finish?next=" + encodeURIComponent(login.dataset.next), answer(cred), "application/json");
    }));
  }

  const add = document.querySelector("[data-passkey-add]");
  if (add) {
    add.hidden = false;
    add.addEventListener("submit", (ev) => {
      ev.preventDefault();
      run(add.querySelector("button"), async () => {
        const { publicKey } = await send("/settings/security/passkeys", new URLSearchParams(new FormData(add)));
        publicKey.challenge = dec(publicKey.challenge);
        publicKey.user.id = dec(publicKey.user.id);
        publicKey.excludeCredentials = ids(publicKey.excludeCredentials);
        const cred = await navigator.credentials.create({ publicKey });
        return send("/settings/security/passkeys/finish", answer(cred), "application/json");
      });
    });
  }
})();
