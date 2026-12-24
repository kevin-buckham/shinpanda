import React, { useState } from "react";
import {
  defaultTiming,
  divisionPlan,
  entrantLabel,
  formats,
} from "./preparation-model.mjs";
import "./division-settings.css";

function useCommand(act) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  async function submit(command, success = "") {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      await act(command);
      setMessage(success);
      return true;
    } catch (err) {
      setError(err.message);
      return false;
    } finally {
      setBusy(false);
    }
  }
  return { busy, submit, error, message };
}

function Feedback({ error, message }) {
  return (
    <>
      {error && <p role="alert">{error}</p>}
      {message && <p role="status">{message}</p>}
    </>
  );
}
function TeamForm({ roster, activities, submit }) {
  const [lines, setLines] = useState(() => ({
    redLine: Array(5).fill(""),
    whiteLine: Array(5).fill(""),
  }));
  const group = ["Team 1", "Team 2"].find(
    (g) => !activities.some((a) => a.group === g),
  );
  if (!group) return null;
  return (
    <details>
      <summary>Add {group} (5-a-side)</summary>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (
            await submit({ action: "prepare", group, format: "team", ...lines })
          )
            setLines({
              redLine: Array(5).fill(""),
              whiteLine: Array(5).fill(""),
            });
        }}
      >
        <p className="muted">Five individual bouts in lineup order.</p>
        {Array.from({ length: 5 }, (_, i) => (
          <div className="prep-fields" key={i}>
            {["redLine", "whiteLine"].map((side) => (
              <label key={side}>
                {side === "redLine" ? "Red" : "White"} ·{" "}
                {["Senpo", "Jiho", "Chuken", "Fukusho", "Taisho"][i]}
                <select
                  required
                  value={lines[side][i]}
                  onChange={(e) =>
                    setLines({
                      ...lines,
                      [side]: lines[side].map((v, j) =>
                        i === j ? e.target.value : v,
                      ),
                    })
                  }
                >
                  <option value="">Choose entrant</option>
                  {roster
                    .filter(
                      (p) =>
                        p.status !== "withdrawn" &&
                        !lines[
                          side === "redLine" ? "whiteLine" : "redLine"
                        ].includes(p.id),
                    )
                    .map((p) => (
                      <option key={p.id} value={p.id}>
                        {entrantLabel(p, roster)}
                      </option>
                    ))}
                </select>
              </label>
            ))}
          </div>
        ))}
        <button>Save lineup</button>
      </form>
    </details>
  );
}

function DivisionDuration({ row, timing, submit }) {
  const [minutes, setMinutes] = useState(row.override || "");
  const [tiePreset, setTiePreset] = useState(
    row.tiePreset || (row.format === "round-robin" ? "draw" : "encho-unlimited"),
  );
  return (
    <form
      className="division-duration"
      onSubmit={(e) => {
        e.preventDefault();
        submit(
          {
            action: "division",
            group: row.group,
            minutes: minutes === "" ? 0 : Number(minutes),
            tiePreset,
          },
          "Division rules saved.",
        );
      }}
    >
      <div className="prep-fields">
        <label>
          Bout length (min)
          <input
            type="number"
            min="1"
            max="1440"
            value={minutes}
            placeholder={`Session default (${timing.minutes})`}
            onChange={(e) => setMinutes(e.target.value)}
          />
        </label>
        <label>
          If the score is tied when time runs out
          <select
            value={tiePreset}
            onChange={(e) => setTiePreset(e.target.value)}
          >
            <option value="draw">Draw (hikiwake)</option>
            <option value="encho-hantei">
              One overtime (encho), then referees decide (hantei)
            </option>
            <option value="encho-unlimited">
              Overtime (encho) until someone scores
            </option>
          </select>
        </label>
      </div>
      <div className="buttons">
        <button>Save rules</button>
      </div>
    </form>
  );
}

export function Divisions({
  session,
  act,
  group,
  onGroupChange,
  onAddCompetitors,
  onStartBout,
  onViewDraw,
}) {
  const command = useCommand(act);
  const [name, setName] = useState("");
  const [preview, setPreview] = useState(null);
  const [previewErr, setPreviewErr] = useState("");
  const [previewBusy, setPreviewBusy] = useState(false);
  const [orderMode, setOrderMode] = useState("shuffle");
  const [seed, setSeed] = useState(() => Math.floor(Date.now() % 1000000));
  const [confirmDiscard, setConfirmDiscard] = useState(false);
  const plan = divisionPlan(session);
  const row = plan.rows.find((r) => r.group === group) || plan.rows[0];
  const divInfo = (session.divisions || []).find((d) => d.group === row?.group);
  const activity = (session.activities || []).find((a) => a.group === row?.group);
  const rowWithMeta = row ? { ...row, tiePreset: divInfo?.tiePreset || "" } : null;
  const { timing } = plan;
  const groupName = name.trim();

  // Compute a conservative mathematical lower bound on first-round same-dojo
  // pairings, accounting for bracket byes in single elimination and odd opening splits.
  const dojoMinInfo = (() => {
    const entrants = row?.entrants || [];
    const total = entrants.length;
    if (total < 2) return { minSameDojo: 0, topDojo: "", topCount: 0, total };
    if (row?.format === "opening-split" && total % 2 === 1) {
      // Odd opening splits use a 3-way group where pairings overlap; skip lower-bound claim.
      return { minSameDojo: 0, topDojo: "", topCount: 0, total };
    }
    const counts = new Map();
    for (const p of entrants) {
      const d = (p.dojo || "").trim();
      if (!d) continue;
      counts.set(d, (counts.get(d) || 0) + 1);
    }
    let topDojo = "";
    let topCount = 0;
    for (const [d, c] of counts.entries()) {
      if (c > topCount) {
        topDojo = d;
        topCount = c;
      }
    }
    const others = total - topCount;
    let byeAllowance = total % 2;
    if (row?.format === "single") {
      let pow2 = 1;
      while (pow2 < total) pow2 *= 2;
      byeAllowance = pow2 - total;
    }
    const excess = topCount - others - byeAllowance;
    const minSameDojo = Math.max(0, Math.floor(excess / 2));
    return { minSameDojo, topDojo, topCount, total };
  })();

  async function loadPreview(targetGroup, targetFormat, mode, nextSeed) {
    setPreviewBusy(true);
    setPreviewErr("");
    try {
      const qs = new URLSearchParams({
        group: targetGroup,
        format: targetFormat,
        orderMode: mode,
        seed: String(nextSeed),
      });
      const res = await fetch(
        `/api/sessions/${encodeURIComponent(session.id)}/preview-draw?${qs}`,
      );
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "Couldn't build the preview. Try again.");
      setPreview(data);
    } catch (e) {
      setPreview(null);
      setPreviewErr(e.message || "Couldn't build the preview. Try again.");
    } finally {
      setPreviewBusy(false);
    }
  }
  let nameError = "";
  if (/^team [12]$/i.test(groupName)) {
    nameError = "Team 1 and Team 2 are reserved for five-a-side training.";
  } else if (
    plan.rows.some((r) => r.group.toLowerCase() === groupName.toLowerCase())
  ) {
    nameError = "A division with this name already exists.";
  }
  return (
    <fieldset className="division-setup" disabled={command.busy}>
      <div className="registration-heading">
        <h2>Divisions</h2>
        {onStartBout && (
          <button type="button" className="quick-link" onClick={onStartBout}>
            Start a bout
          </button>
        )}
      </div>
      <div className="division-layout">
        <section aria-label="Division list">
          <div className="division-list">
            {plan.rows.map((r) => (
              <button
                type="button"
                key={r.group}
                aria-pressed={r.group === row.group}
                onClick={() => onGroupChange(r.group)}
              >
                <strong>{r.group}</strong>
                <span>
                  {r.entrants.length} competitors · {r.count} bouts · {r.court}{" "}
                  min
                </span>
              </button>
            ))}
          </div>
          <details>
            <summary>Add a division</summary>
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                if (!groupName || nameError) return;
                if (
                  await command.submit({
                    action: "add-division",
                    group: groupName,
                    minutes: 0,
                  })
                ) {
                  setName("");
                  onGroupChange(groupName);
                }
              }}
            >
              <label>
                New division name
                <input
                  required
                  aria-invalid={Boolean(nameError)}
                  aria-describedby={
                    nameError ? "division-name-error" : undefined
                  }
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              {nameError && (
                <p id="division-name-error" role="status">
                  {nameError}
                </p>
              )}
              <button disabled={!groupName || Boolean(nameError)}>
                Add division
              </button>
            </form>
          </details>
        </section>
        <section aria-label="Division plan">
          {row && (
            <article key={row.group}>
              <h3>{row.group}</h3>
              {row.saved ? (
                <p>{formats[row.format]} · Draw saved</p>
              ) : (
                <label>
                  Format
                  <select
                    value={row.format}
                    onChange={(e) => {
                      setPreview(null);
                      setPreviewErr("");
                      command.submit({
                        action: "division-format",
                        group: row.group,
                        format: e.target.value,
                      });
                    }}
                  >
                    {Object.entries(formats)
                      .filter(([key]) => key !== "team")
                      .map(([key, label]) => (
                        <option key={key} value={key}>
                          {label}
                        </option>
                      ))}
                  </select>
                </label>
              )}
              <p aria-live="polite">
                <strong>
                  {row.entrants.length} competitors · {row.count} bouts ·{" "}
                  {row.court} min on court
                </strong>
              </p>
              <p>
                {row.duration} min per bout + {timing.change} min changeover
              </p>
              {!row.saved && row.entrants.length < 2 && (
                <p className="muted">
                  Add at least 2 competitors to generate matches.
                </p>
              )}
              <div className="buttons">
                <button
                  type="button"
                  className={
                    !row.saved && row.entrants.length < 2
                      ? "primary"
                      : undefined
                  }
                  onClick={() => onAddCompetitors(row.group)}
                >
                  Add competitors
                </button>
                {row.saved ? (
                  <>
                    <button
                      className="primary"
                      type="button"
                      onClick={() => onViewDraw(row.group)}
                    >
                      View matches
                    </button>
                    {activity?.canDiscard && !confirmDiscard && (
                      <button
                        type="button"
                        onClick={() => setConfirmDiscard(true)}
                      >
                        Redo matches
                      </button>
                    )}
                  </>
                ) : (
                  <button
                    type="button"
                    className={row.entrants.length >= 2 ? "primary" : undefined}
                    disabled={row.entrants.length < 2 || previewBusy}
                    onClick={() => {
                      const nextSeed = Math.floor(Date.now() % 1000000);
                      setSeed(nextSeed);
                      loadPreview(row.group, row.format, orderMode, nextSeed);
                    }}
                  >
                    Generate {row.group} matches…
                  </button>
                )}
              </div>

              {confirmDiscard && row.saved && activity?.canDiscard && (
                <div className="swap-confirm-card" role="region" aria-label="Confirm redo matches">
                  <strong>Start over with {row.group} matches?</strong>
                  <p className="muted">
                    The competitor list stays. Throw away any court sheets you already printed.
                  </p>
                  <div className="buttons">
                    <button
                      type="button"
                      className="danger"
                      onClick={async () => {
                        setConfirmDiscard(false);
                        setPreview(null);
                        await command.submit(
                          { action: "discard-draw", group: row.group },
                          `${row.group} matchups cleared.`,
                        );
                      }}
                    >
                      Start over
                    </button>
                    <button
                      type="button"
                      onClick={() => setConfirmDiscard(false)}
                    >
                      Cancel
                    </button>
                  </div>
                </div>
              )}

              {previewErr && <p role="alert">{previewErr}</p>}

              {!row.saved &&
                preview &&
                preview.group === row.group &&
                preview.format === row.format && (
                <div className="swap-confirm-card" role="region" aria-label="Preview generated matches">
                  <div className="row spread">
                    <strong>
                      Match preview · {preview.matchCount} bouts
                    </strong>
                    {orderMode === "shuffle" && (
                      <button
                        type="button"
                        onClick={() => {
                          const nextSeed = seed + 1;
                          setSeed(nextSeed);
                          loadPreview(row.group, row.format, "shuffle", nextSeed);
                        }}
                      >
                        Re-shuffle
                      </button>
                    )}
                  </div>
                  <div className="buttons" role="group" aria-label="Pairing order">
                    <button
                      type="button"
                      aria-pressed={orderMode === "shuffle"}
                      onClick={() => {
                        setOrderMode("shuffle");
                        loadPreview(row.group, row.format, "shuffle", seed);
                      }}
                    >
                      Shuffle &amp; separate dojos
                    </button>
                    <button
                      type="button"
                      aria-pressed={orderMode === "roster"}
                      onClick={() => {
                        setOrderMode("roster");
                        loadPreview(row.group, row.format, "roster", seed);
                      }}
                    >
                      Keep roster order
                    </button>
                  </div>
                  <p className="muted">
                    {preview.format === "round-robin"
                      ? "Everyone fights everyone, so dojos can’t be separated."
                      : preview.sameDojoPairs === 0
                        ? "No first-round bouts between people from the same dojo."
                        : dojoMinInfo.minSameDojo > 0 &&
                            preview.sameDojoPairs <= dojoMinInfo.minSameDojo
                          ? `Best possible separation achieved — ${preview.sameDojoPairs} ${dojoMinInfo.topDojo} ${preview.sameDojoPairs === 1 ? "bout is" : "bouts are"} unavoidable (${dojoMinInfo.topCount} of ${dojoMinInfo.total} are ${dojoMinInfo.topDojo}).`
                          : `${preview.sameDojoPairs} first-round ${preview.sameDojoPairs === 1 ? "bout is" : "bouts are"} between people from the same dojo. Try Re-shuffle.`}
                  </p>
                  <ol className="entry-preview">
                    {(preview.pairs || []).map((p, i) => (
                      <li key={i}>
                        <strong>{p.label}:</strong> {p.red} vs {p.white}
                        {p.sameDojo && <small className="muted"> · same dojo</small>}
                      </li>
                    ))}
                  </ol>
                  {preview.matchCount > (preview.pairs || []).length && (
                    <p className="muted">
                      <small>
                        and {preview.matchCount - (preview.pairs || []).length}{" "}
                        more bouts
                      </small>
                    </p>
                  )}
                  <div className="buttons">
                    <button
                      type="button"
                      className="primary"
                      onClick={async () => {
                        const ok = await command.submit(
                          {
                            action: "prepare",
                            group: preview.group,
                            format: preview.format,
                            orderMode: preview.orderMode,
                            seed: preview.seed,
                            entrants: preview.entrants,
                          },
                          `${preview.group} matches generated.`,
                        );
                        if (ok) setPreview(null);
                      }}
                    >
                      Use these matches
                    </button>
                    <button type="button" onClick={() => setPreview(null)}>
                      Cancel
                    </button>
                  </div>
                </div>
              )}

              <DivisionDuration
                key={`${row.group}:${row.override}:${rowWithMeta?.tiePreset}`}
                row={rowWithMeta}
                timing={timing}
                submit={command.submit}
              />
              <Feedback {...command} />
            </article>
          )}
          <article>
            <h3>Session estimate</h3>
            <p aria-live="polite">
              <strong>
                {plan.bouts} bouts · {plan.minutes} min
              </strong>{" "}
              of {timing.budget} min available
              {plan.bouts === 0 && " (setup & breaks only)"}
            </p>
            <small>Includes setup, rotations, and breaks.</small>
          </article>
          {plan.teams.map((a) => (
            <article key={a.id}>
              <h3>{a.group}</h3>
              <p>Five positions saved</p>
              <button type="button" onClick={() => onViewDraw(a.group)}>
                View matches
              </button>
            </article>
          ))}
          <TeamForm
            roster={session.roster || []}
            activities={session.activities || []}
            submit={command.submit}
          />
        </section>
      </div>
    </fieldset>
  );
}

const timingFields = [
  ["minutes", "Default bout length"],
  ["change", "Changeover between bouts"],
  ["budget", "Time available"],
  ["setup", "Setup"],
  ["rotations", "Rotations"],
  ["delays", "Delays"],
  ["discussion", "Discussion"],
];

export function SessionSettings({ session, act }) {
  const command = useCommand(act);
  const [expected, setExpected] = useState(() => ({
    name: session.name,
    date: session.date.slice(0, 10),
    court: session.court,
    timing: { ...defaultTiming, ...session.timing },
    nameOrder: session.nameOrder || "as-written",
    markNotation: session.markNotation || "latin",
    circleRule: session.circleRule || "match-first",
    attributionPolicy: session.attributionPolicy || "none",
  }));
  async function save(e) {
    e.preventDefault();
    const fields = new FormData(e.currentTarget);
    const updatedTiming = Object.fromEntries(
      timingFields.map(([key]) => [key, Number(fields.get(key))]),
    );
    const changes = {
      name: fields.get("name").trim(),
      date: fields.get("date"),
      court: fields.get("court").trim(),
      nameOrder: fields.get("nameOrder"),
      markNotation: fields.get("markNotation"),
      circleRule: fields.get("circleRule"),
      attributionPolicy: fields.get("attributionPolicy"),
      timing: updatedTiming,
    };
    const saved = await command.submit(
      { action: "settings", expectedSettings: expected, ...changes },
      "Session settings saved.",
    );
    if (saved) setExpected(changes);
  }
  return (
    <fieldset className="division-setup settings-pane" disabled={command.busy}>
      <h2>Session settings</h2>
      <form onSubmit={save}>
        <h3>Session details</h3>
        <div className="prep-fields">
          <label>
            Session name
            <input name="name" required defaultValue={expected.name} />
          </label>
          <label>
            Date
            <input
              type="date"
              name="date"
              required
              defaultValue={expected.date}
            />
          </label>
          <label>
            Court name
            <input name="court" required defaultValue={expected.court} />
          </label>
        </div>
        <h3>Volunteer sign-in</h3>
        <div className="prep-fields">
          <label>
            Require volunteer name
            <select
              name="attributionPolicy"
              defaultValue={expected.attributionPolicy}
            >
              <option value="none">Not required (club play)</option>
              <option value="corrections">
                Corrections &amp; overrides only
              </option>
              <option value="all">All bouts &amp; corrections (taikai)</option>
            </select>
          </label>
        </div>
        <p className="muted">
          Full name saved in log; initials shown on court.
        </p>
        <h3>Display</h3>
        <div className="prep-fields">
          <label>
            Name order
            <select name="nameOrder" defaultValue={expected.nameOrder}>
              <option value="as-written">As entered</option>
              <option value="family-first">Family name first</option>
              <option value="given-first">Given name first</option>
            </select>
          </label>
          <label>
            Scorecard marks
            <select name="markNotation" defaultValue={expected.markNotation}>
              <option value="latin">Latin (M K D T)</option>
              <option value="kana">Kana (メ コ ド ツ)</option>
            </select>
          </label>
          <label>
            Which points get a circle (◯)?
            <select name="circleRule" defaultValue={expected.circleRule}>
              <option value="match-first">
                Only the first point of the bout (AJKF standard)
              </option>
              <option value="per-side">Each competitor’s first point</option>
            </select>
          </label>
        </div>
        <h3>Time budget</h3>
        <div className="prep-fields">
          {timingFields.map(([key, label]) => (
            <label key={key}>
              {label} (min)
              <input
                name={key}
                type="number"
                min={["minutes", "budget"].includes(key) ? 1 : 0}
                max="1440"
                required
                defaultValue={expected.timing[key]}
              />
            </label>
          ))}
        </div>
        <button className="primary">Save settings</button>
      </form>
      <Feedback {...command} />
    </fieldset>
  );
}
