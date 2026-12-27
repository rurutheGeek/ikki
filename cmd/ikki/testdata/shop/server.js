// A store that does not exist, for the tests of integrations with a login.
const SHOP = "https://shop.example";

async function token(grant, expired) {
  const r = await fetch(`${SHOP}/token`, { method: "POST", body: new URLSearchParams(grant) });
  if (!r.ok) throw new Error(expired);
  return r.json();
}

ikki.integration("shop_library", {
  async login({ settings }) {
    const { refresh_token } = await token({ grant_type: "authorization_code", code: settings.code }, "The code is not accepted: log in again.");
    return { refresh_token };
  },
  async run({ session, keep }) {
    const { access_token, refresh_token } = await token({ grant_type: "refresh_token", refresh_token: session.refresh_token }, "The login has ended.");
    await keep({ refresh_token });
    const games = await ikki.json(`${SHOP}/games`, { headers: { authorization: `Bearer ${access_token}` } });
    return games.map((x) => ({ lot: "video_game", title: x.title, store_ids: { gog: String(x.id) } }));
  },
});
