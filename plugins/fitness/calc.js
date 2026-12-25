// What a workout adds up to. The records have the shape of Ryot's, and the
// numbers are worked out like Ryot does, so that files go both ways.
export const num = (x) => (x === null || x === undefined || x === "" || !Number.isFinite(Number(x)) ? null : Number(x));

// what is counted for each kind of exercise, and what its records are
export const LOTS = {
  reps_and_weight: { fields: ["weight", "reps"], bests: ["weight", "one_rm", "volume", "reps"] },
  reps: { fields: ["reps"], bests: ["reps"] },
  duration: { fields: ["duration"], bests: ["time"] },
  reps_and_duration: { fields: ["reps", "duration"], bests: ["reps", "time"] },
  distance_and_duration: { fields: ["distance", "duration"], bests: ["distance", "time", "pace"] },
  reps_and_duration_and_distance: { fields: ["reps", "distance", "duration"], bests: ["reps", "distance", "time", "pace"] },
};
export const lotOf = (lot) => LOTS[lot] ? lot : "reps_and_weight";

export function best(kind, { weight, reps, duration, distance }) {
  [weight, reps, duration, distance] = [weight, reps, duration, distance].map(num);
  switch (kind) {
    case "weight": return weight;
    case "reps": return reps;
    case "time": return duration;
    case "distance": return distance;
    case "volume": return weight === null || reps === null ? null : weight * reps;
    case "pace": return distance === null || !duration ? null : distance / duration;
    case "one_rm":
      if (weight === null || reps === null) return null;
      return reps < 10 ? (weight * 36) / (37 - reps) : weight * (1 + reps / 30);
  }
  return null;
}

export function totals(sets) {
  const t = { reps: 0, weight: 0, duration: 0, distance: 0, rest_time: 0 };
  for (const s of sets) {
    const x = s.statistic || {};
    t.reps += num(x.reps) || 0;
    t.weight += (num(x.weight) || 0) * (num(x.reps) || 0);
    t.duration += num(x.duration) || 0;
    t.distance += num(x.distance) || 0;
    t.rest_time += num(s.rest_time) || 0;
  }
  return t;
}

// Ryot writes "Metric" and "Imperial"
export const imperial = (unit) => String(unit).toLowerCase() === "imperial";

// kilograms and kilometres, to add up and compare what was noted in different units
export const metric = (unit, kind, value) =>
  value === null || !imperial(unit) ? value
    : ["weight", "one_rm", "volume"].includes(kind) ? value * 0.45359237
      : ["distance", "pace"].includes(kind) ? value * 1.609344 : value;

// Walks through all workouts, oldest first. Answers the records of every
// exercise, and which sets were a record on their day ("workout id/exercise/set").
export function history(workouts) {
  const exercises = new Map(), records = new Map();
  for (const w of [...workouts].sort((a, b) => Date.parse(a.end_time) - Date.parse(b.end_time))) {
    w.information.exercises.forEach((e, i) => {
      if (!exercises.has(e.id)) exercises.set(e.id, { times: [], bests: {} });
      const known = exercises.get(e.id);
      if (known.times.at(-1)?.workout !== w) known.times.push({ workout: w, entries: [] });
      known.times.at(-1).entries.push(e);
      for (const kind of LOTS[lotOf(e.lot)].bests) {
        let top = null;
        e.sets.forEach((s, n) => {
          const value = metric(e.unit_system, kind, best(kind, s.statistic || {}));
          if (value > 0 && (!top || value > top.value)) top = { kind, value, set: n, entry: e, workout: w };
        });
        if (!top || top.value <= (known.bests[kind]?.value || 0) * (1 + 1e-9)) continue;
        known.bests[kind] = top;
        const place = `${w.id}/${i}/${top.set}`;
        records.set(place, [...(records.get(place) || []), kind]);
      }
    });
  }
  return { exercises, records };
}

const text = (x) => (x === null ? undefined : String(Math.round(x * 1e6) / 1e6));

// completes the details of a workout or template before it is stored
export function complete(details, records) {
  const sum = { reps: 0, weight: 0, duration: 0, distance: 0, rest_time: 0, personal_bests_achieved: 0 };
  const strings = (t, bests) => ({ reps: text(t.reps), weight: text(t.weight), duration: text(t.duration), distance: text(t.distance),
    rest_time: Math.min(65535, Math.round(t.rest_time)), personal_bests_achieved: bests });
  const exercises = details.information.exercises.map((e, i) => {
    const lot = lotOf(e.lot);
    let achieved = 0;
    const sets = e.sets.map((s, n) => {
      const statistic = {};
      for (const f of LOTS[lot].fields) if (num(s.statistic[f]) !== null) statistic[f] = text(num(s.statistic[f]));
      for (const f of ["one_rm", "volume", "pace"]) {
        const value = best(f, statistic);
        if (value !== null && value >= 0) statistic[f] = text(value);
      }
      const personal_bests = records?.get(`${details.id}/${i}/${n}`) || [];
      achieved += personal_bests.length;
      return { ...s, statistic, totals: statistic.volume === undefined ? {} : { weight: statistic.volume }, personal_bests };
    });
    const t = totals(sets);
    for (const k of Object.keys(t)) sum[k] += t[k];
    sum.personal_bests_achieved += achieved;
    return { ...e, lot, sets, total: strings(t, achieved) };
  });
  const score = (s) => ["duration", "distance", "reps", "weight"].reduce((n, f) => n + (num(s.statistic[f]) || 0), 0);
  return {
    ...details,
    information: { ...details.information, exercises },
    summary: {
      focused: { lots: [], levels: [], forces: [], muscles: [], equipments: [], ...details.summary?.focused },
      total: strings(sum, sum.personal_bests_achieved),
      exercises: exercises.map((e) => ({ id: e.id, lot: e.lot, unit_system: e.unit_system, num_sets: e.sets.length,
        best_set: e.sets.reduce((a, b) => (a && score(a) >= score(b) ? a : b), null) })),
    },
  };
}

// a moment the way it is in the key of a measurement
export const moment = (t) => new Date(t).toISOString().replace(/\.?0*Z$/, (z, at, all) => (all.includes(".") ? "Z" : z));
