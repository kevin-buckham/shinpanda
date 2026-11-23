import Absences from './Absences'
import React, { useState } from "react";
import {
  boutCount,
  courtMinutes,
  defaultTiming,
  entrantLabel,
  formats,
} from "./preparation-model.mjs";
import "./preparation.css";

const groups = ["Juniors", "Adults"];
const statuses = {
  ready: "Ready",
  waiting: "Not ready",
  withdrawn: "Withdrawn",
};
const allowances = {
  minutes: "Bout",
  change: "Changeover",
  setup: "Setup",
  rotations: "Rotations",
  delays: "Delays",
  discussion: "Discussion",
  budget: "Time available",
};

function GroupSelect({ value, onChange }) {
  return (
    <label>
      Group
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {groups.map((g) => (
          <option key={g}>{g}</option>
        ))}
      </select>
    </label>
  );
}

function Register({ submit }) {
  const [group, setGroup] = useState("Juniors");
  const [dojo, setDojo] = useState("");
  const [names, setNames] = useState("");
  async function add(e) {
    e.preventDefault();
    const entries = names
      .split(/\r?\n/)
      .map((n) => n.trim())
      .filter(Boolean);
    if (
      entries.length &&
      (await submit({
        action: "register",
        group,
        names: entries,
        dojo: dojo.trim(),
      }))
    )
      setNames("");
  }
  return (
    <form onSubmit={add}>
      <div className="prep-fields">
        <GroupSelect value={group} onChange={setGroup} />
        <label>
          Dojo (optional)
          <input value={dojo} onChange={(e) => setDojo(e.target.value)} />
        </label>
      </div>
      <label>
        Names
        <textarea
          required
          rows="3"
          value={names}
          onChange={(e) => setNames(e.target.value)}
          placeholder="One name per line"
          onKeyDown={(e) => {
            if (
              e.key === "Enter" &&
              !e.shiftKey &&
              !e.nativeEvent.isComposing
            ) {
              e.preventDefault();
              e.currentTarget.form.requestSubmit();
            }
          }}
        />
      </label>
      <button>Add to roster</button>
    </form>
  );
}

function EditPerson({ person, roster, session, submit, close, timing }) {
  const [draft, setDraft] = useState({
    ...person,
    dojo: person.dojo || "",
    status: person.status || "ready",
  });
  const [choice, setChoice] = useState("");
  const [opponent, setOpponent] = useState("");
  const options = session.options?.[person.id] || [];
  const selected = options[Number(choice)];
  const bouts = (session.queue || []).filter(
    (b) =>
      (b.redID === person.id || b.whiteID === person.id) &&
      !b.done &&
      !b.started &&
      b.id !== session.activeBout,
  );
  function field(k, v) {
    setDraft((d) => ({ ...d, [k]: v }));
  }
  async function edit(e) {
    e.preventDefault();
    if (
      await submit({
        action: "edit",
        entrantID: person.id,
        name: draft.name.trim(),
        group: draft.group,
        dojo: draft.dojo.trim(),
        status: draft.status,
      })
    )
      close();
  }
  return (
    <div className="prep-editor">
      <form onSubmit={edit}>
        <h4>Edit {entrantLabel(person, roster)}</h4>
        <div className="prep-fields">
          <label>
            Name
            <input
              value={draft.name}
              required
              onChange={(e) => field("name", e.target.value)}
            />
          </label>
          <GroupSelect
            value={draft.group}
            onChange={(v) => field("group", v)}
          />
          <label>
            Dojo
            <input
              value={draft.dojo}
              onChange={(e) => field("dojo", e.target.value)}
            />
          </label>
          <label>
            Availability
            <select
              value={draft.status}
              onChange={(e) => field("status", e.target.value)}
            >
              {Object.entries(statuses).map(([v, l]) => (
                <option key={v} value={v}>
                  {l}
                </option>
              ))}
            </select>
          </label>
        </div>
        {(draft.status !== person.status || draft.group !== person.group) && (
          <div>
            <strong>
              {bouts.length} future pairings ·{" "}
              {bouts.length * (+timing.minutes + +timing.change)} min scheduled
            </strong>
            {bouts.map((b) => (
              <div key={b.id}>
                {b.red || b.redName} / {b.white || b.whiteName}
              </div>
            ))}
            {draft.status === "withdrawn" && (
              <p>
                Review these calls after withdrawal. Award a forfeit separately
                if the referees decide one.
              </p>
            )}
          </div>
        )}
        <div className="prep-actions">
          <button>Save changes</button>
          <button type="button" onClick={close}>
            Cancel
          </button>
        </div>
      </form>
      {options.length > 0 && (
        <form
          onSubmit={async (e) => {
            e.preventDefault();
            if (
              await submit({
                action: "late",
                entrantID: person.id,
                group: selected.group,
                option: selected,
                opponentID: opponent || selected.opponent_id || "",
              })
            )
              close();
          }}
        >
          <label>
            Place in a prepared activity
            <select
              required
              value={choice}
              onChange={(e) => {
                setChoice(e.target.value);
                setOpponent("");
              }}
            >
              <option value="">Choose placement</option>
              {options.map((o, i) => (
                <option key={i} value={i}>
                  {o.description}
                </option>
              ))}
            </select>
          </label>
          {choice !== "" &&
            selected?.kind?.includes("friendly") &&
            !selected.opponent_id && (
              <label>
                Opponent
                <select
                  value={opponent}
                  required
                  onChange={(e) => setOpponent(e.target.value)}
                >
                  <option value="">Choose opponent</option>
                  {roster
                    .filter(
                      (p) => p.id !== person.id && p.status !== "withdrawn",
                    )
                    .map((p) => (
                      <option key={p.id} value={p.id}>
                        {entrantLabel(p, roster)}
                      </option>
                    ))}
                </select>
              </label>
            )}
          <button disabled={choice === ""}>Accept placement</button>
        </form>
      )}
    </div>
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

export default function Preparation({ session, act }) {
  const roster = session.roster || [],
    activities = session.activities || [];
  const [editing, setEditing] = useState("");
  const [formatsByGroup, setFormats] = useState({
    Juniors: "round-robin",
    Adults: "opening-split",
  });
  const [timing, setTiming] = useState({ ...defaultTiming, ...session.timing });
  const [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  async function submit(data) {
    setBusy(true);
    setError("");
    try {
      await act(data);
      return true;
    } catch (e) {
      setError(e.message);
      return false;
    } finally {
      setBusy(false);
    }
  }
  const people = (g) =>
    roster.filter((p) => p.group === g && p.status !== "withdrawn");
  const count = (g) => boutCount(formatsByGroup[g], people(g).length);
  const total =
    activities.reduce((n, a) => n + a.count, 0) +
    groups.reduce(
      (n, g) => n + (activities.some((a) => a.group === g) ? 0 : count(g)),
      0,
    );
  const mins = courtMinutes(total, timing);
  return (
    <fieldset disabled={busy} className="club-prep">
      <section>
        <h2>Practice roster</h2>
        <Absences session={session} submit={submit} />
        <Register submit={submit} />
        {groups.map((g) => (
          <div key={g} className="prep-group">
            <h3>
              {g} <small>{roster.filter((p) => p.group === g).length}</small>
            </h3>
            {roster
              .filter((p) => p.group === g)
              .map((p) => (
                <div key={p.id}>
                  {editing === p.id ? (
                    <EditPerson
                      person={p}
                      session={session}
                      roster={roster}
                      submit={submit}
                      close={() => setEditing("")}
                      timing={timing}
                    />
                  ) : (
                    <button
                      className="prep-row"
                      type="button"
                      onClick={() => setEditing(p.id)}
                    >
                      <span>
                        {entrantLabel(p, roster)}
                        {p.dojo &&
                          !roster.some(
                            (q) => q.id !== p.id && q.name === p.name,
                          ) && <small> · {p.dojo}</small>}
                      </span>
                      <small>{statuses[p.status] || "Ready"} · Edit</small>
                    </button>
                  )}
                </div>
              ))}
          </div>
        ))}
      </section>
      <section>
        <h2>Activities</h2>
        {groups.map((g) => {
          const saved = activities.find((a) => a.group === g);
          return (
            <div key={g} className="prep-group">
              <h3>{g}</h3>
              {saved ? (
                <p>
                  {formats[saved.format] || saved.format} · {saved.count} bouts
                  · Draw saved
                </p>
              ) : (
                <>
                  <label>
                    Format
                    <select
                      value={formatsByGroup[g]}
                      onChange={(e) =>
                        setFormats({ ...formatsByGroup, [g]: e.target.value })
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
                  <p>
                    {people(g).length} entrants · {count(g)} bouts ·{" "}
                    {count(g) * (+timing.minutes + +timing.change)} min on court
                  </p>
                  <button
                    type="button"
                    disabled={people(g).length < 2}
                    onClick={() =>
                      submit({
                        action: "prepare",
                        group: g,
                        format: formatsByGroup[g],
                        entrants: people(g).map((p) => p.id),
                      })
                    }
                  >
                    Accept {g.toLowerCase()} draw
                  </button>
                </>
              )}
            </div>
          );
        })}
        {activities
          .filter((a) => a.format === "team")
          .map((a) => (
            <p key={a.id}>{a.group} · Five positions saved</p>
          ))}
        <TeamForm roster={roster} activities={activities} submit={submit} />
        <h3>Session estimate</h3>
        <p aria-live="polite">
          <strong>
            {total} bouts · {mins} min
          </strong>{" "}
          of {timing.budget} min available
        </p>
        <details>
          <summary>Time allowances</summary>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              submit({ action: "timing", timing });
            }}
          >
            <div className="prep-fields">
              {Object.entries(allowances).map(([key, label]) => (
                <label key={key}>
                  {label} (min)
                  <input
                    required
                    type="number"
                    min={key === "minutes" || key === "budget" ? 1 : 0}
                    value={timing[key]}
                    onChange={(e) =>
                      setTiming({
                        ...timing,
                        [key]:
                          e.target.value === "" ? "" : Number(e.target.value),
                      })
                    }
                  />
                </label>
              ))}
            </div>
            <button>Save allowances</button>
          </form>
        </details>
      </section>
      {error && <p role="alert">{error}</p>}
    </fieldset>
  );
}
