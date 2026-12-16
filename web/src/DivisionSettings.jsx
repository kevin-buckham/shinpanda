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
      <summary>Prepare {group.toLowerCase()} · five-a-side training</summary>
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
        <p>
          Five individual results in lineup order. Players can appear again in
          another position.
        </p>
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
        <button>Save five-position lineup</button>
      </form>
    </details>
  );
}

function DivisionDuration({ row, timing, submit }) {
  const [minutes, setMinutes] = useState(row.override || "");
  return (
    <form
      className="division-duration"
      onSubmit={(e) => {
        e.preventDefault();
        submit(
          { action: "division", group: row.group, minutes: Number(minutes) },
          "Bout length saved.",
        );
      }}
    >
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
      <button>Save bout length</button>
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
  const plan = divisionPlan(session);
  const row = plan.rows.find((r) => r.group === group) || plan.rows[0];
  const { timing } = plan;
  const groupName = name.trim();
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
                    onChange={(e) =>
                      command.submit({
                        action: "division-format",
                        group: row.group,
                        format: e.target.value,
                      })
                    }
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
                <p>
                  A draw needs at least two competitors. Add{" "}
                  {row.entrants.length === 0
                    ? "two competitors"
                    : "one more competitor"}{" "}
                  to {row.group}.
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
                  <button
                    className="primary"
                    type="button"
                    onClick={() => onViewDraw(row.group)}
                  >
                    View draw
                  </button>
                ) : (
                  <button
                    type="button"
                    className={row.entrants.length >= 2 ? "primary" : undefined}
                    disabled={row.entrants.length < 2}
                    onClick={() =>
                      command.submit({
                        action: "prepare",
                        group: row.group,
                        format: row.format,
                        entrants: row.entrants.map((p) => p.id),
                      })
                    }
                  >
                    Create {row.group} draw
                  </button>
                )}
              </div>
              <DivisionDuration
                key={row.override}
                row={row}
                timing={timing}
                submit={command.submit}
              />
            </article>
          )}
          <article>
            <h3>Session estimate</h3>
            <p aria-live="polite">
              <strong>
                {plan.bouts} bouts · {plan.minutes} min
              </strong>{" "}
              of {timing.budget} min available
            </p>
            <small>
              Includes setup, rotations, delays and discussion on one court.
            </small>
          </article>
          {plan.teams.map((a) => (
            <article key={a.id}>
              <h3>{a.group}</h3>
              <p>Five positions saved</p>
              <button type="button" onClick={() => onViewDraw(a.group)}>
                View draw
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
      <Feedback {...command} />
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
        <h3>Volunteer sign-in &amp; attribution</h3>
        <div className="prep-fields">
          <label>
            Require volunteer name
            <select
              name="attributionPolicy"
              defaultValue={expected.attributionPolicy}
            >
              <option value="none">
                Not required (quick club / in-house play)
              </option>
              <option value="corrections">
                Corrections &amp; referee overrides only
              </option>
              <option value="all">
                All bouts &amp; corrections (recommended for formal taikai)
              </option>
            </select>
          </label>
        </div>
        <p>
          Signed-in volunteers are recorded by full name in the event log and
          shown as compact initials on court.
        </p>
        <h3>Display</h3>
        <div className="prep-fields">
          <label>
            Competitor name order
            <select name="nameOrder" defaultValue={expected.nameOrder}>
              <option value="as-written">As entered</option>
              <option value="family-first">Family name first</option>
              <option value="given-first">Given name first</option>
            </select>
          </label>
          <label>
            Scorecard marks
            <select name="markNotation" defaultValue={expected.markNotation}>
              <option value="latin">Latin · M K D T</option>
              <option value="kana">Japanese kana · メ コ ド ツ</option>
            </select>
          </label>
        </div>
        <p>Names with only a full name are always shown as entered.</p>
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
        <button className="primary">Save session settings</button>
      </form>
      <Feedback {...command} />
    </fieldset>
  );
}
