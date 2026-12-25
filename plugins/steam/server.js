// Games from the Steam store, in the language of the server. No key is needed.
const STORE = "https://store.steampowered.com";
const ART = "https://shared.akamai.steamstatic.com/store_item_assets/steam/apps";

const LANGUAGES = {
  de: "german", en: "english", es: "spanish", fr: "french", it: "italian", ja: "japanese", ko: "koreana",
  nl: "dutch", pl: "polish", pt: "portuguese", ru: "russian", sv: "swedish", tr: "turkish", uk: "ukrainian", zh: "schinese",
};
const where = { l: LANGUAGES[ikki.lang] || "english", cc: ikki.lang === "ja" ? "JP" : "US" };

// Steam's genres with the names that ikki's own sources give them
const GENRES = {
  1: "Action", 2: "Strategy", 3: "Role-playing (RPG)", 4: "Casual", 9: "Racing", 18: "Sport", 23: "Indie",
  25: "Adventure", 28: "Simulator", 29: "Massively Multiplayer",
};

const get = (path, query) => ikki.json(`${STORE}/api/${path}/?${new URLSearchParams({ ...query, ...where })}`);

// Most games have a poster at a fixed address; the others only have a wide picture.
async function poster(id, wide) {
  const url = `${ART}/${id}/library_600x900.jpg`;
  try {
    return (await fetch(url, { method: "HEAD" })).ok ? url : wide;
  } catch {
    return wide;
  }
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

// "2004年11月16日", "16 Nov, 2004" or "Nov 16, 2004"; "2027" and "近日登場" give no day.
function day(text) {
  let y, m, d;
  let x = /(\d{4})\D+(\d{1,2})\D+(\d{1,2})/.exec(text);
  if (x) {
    [, y, m, d] = x;
  } else if ((x = /(\d{1,2}) ([A-Z][a-z]{2})[a-z]*,? (\d{4})/.exec(text))) {
    [d, m, y] = [x[1], MONTHS.indexOf(x[2]) + 1, x[3]];
  } else if ((x = /([A-Z][a-z]{2})[a-z]* (\d{1,2}), (\d{4})/.exec(text))) {
    [d, m, y] = [x[2], MONTHS.indexOf(x[1]) + 1, x[3]];
  }
  const two = (n) => String(n).padStart(2, "0");
  return m > 0 ? `${y}-${two(m)}-${two(d)}` : undefined;
}

ikki.source("steam", {
  async search({ query, page }) {
    if (page > 1) return { items: [] }; // Steam answers one page
    const found = (await get("storesearch", { term: query })).items.filter((x) => x.type === "app");
    const items = await Promise.all(found.map(async (x) => ({
      identifier: String(x.id),
      title: x.name,
      image: await poster(x.id, x.tiny_image),
    })));
    return { items, total: items.length };
  },

  async details({ identifier }) {
    if (!/^\d+$/.test(identifier)) return null;
    const answer = (await get("appdetails", { appids: identifier }))?.[identifier];
    if (!answer?.success) return null;
    const x = answer.data;
    // the long text of some games is only pictures
    const about = ikki.text(x.about_the_game ?? ""), short = ikki.text(x.short_description ?? "");
    const date = day(x.release_date?.date ?? "");
    const year = /\d{4}/.exec(x.release_date?.date ?? "");
    const platforms = { windows: "PC (Microsoft Windows)", mac: "Mac", linux: "Linux" };
    return {
      title: x.name,
      description: about.length > short.length ? about : short,
      publish_date: date,
      publish_year: year ? Number(year[0]) : undefined,
      production_status: x.release_date?.coming_soon ? "Unreleased" : "Released",
      provider_rating: x.metacritic?.score,
      is_nsfw: (x.content_descriptors?.ids ?? []).some((id) => id === 3 || id === 4),
      source_url: `${STORE}/app/${identifier}/`,
      images: [await poster(identifier, x.header_image), ...(x.screenshots ?? []).slice(0, 8).map((s) => s.path_full)],
      genres: (x.genres ?? []).map((g) => GENRES[g.id]).filter(Boolean),
      free_creators: [
        ...(x.developers ?? []).map((name) => ({ name, role: "Developer" })),
        ...(x.publishers ?? []).map((name) => ({ name, role: "Publisher" })),
      ],
      specifics: { platforms: Object.keys(platforms).filter((k) => x.platforms?.[k]).map((k) => platforms[k]) },
    };
  },
});
