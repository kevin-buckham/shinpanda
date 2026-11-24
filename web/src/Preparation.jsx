import Absences from "./Absences";
import React, { useRef, useState } from "react";
import {
  defaultTiming,
  displayName,
  entrantLabel,
} from "./preparation-model.mjs";
import "./preparation.css";

import { hasListComma, previewPeople } from "./registration.mjs";
const statuses = {
  ready: "Ready",
  waiting: "Not ready",
  withdrawn: "Withdrawn",
};
function GroupSelect({ groups, value, onChange }) {
  return (
    <label>
      Division
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        {groups.map((g) => (
          <option key={g}>{g}</option>
        ))}
      </select>
    </label>
  );
}

function EditPerson({
  person,
  roster,
  session,
  submit,
  close,
  timing,
  groups,
}) {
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
        given: draft.given || "",
        family: draft.family || "",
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
            Name as entered
            <input
              value={draft.name}
              required
              onChange={(e) => field("name", e.target.value)}
            />
          </label>
          <NameParts values={draft} change={field} />
          <GroupSelect
            groups={groups}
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
              {bouts.reduce(
                (sum, b) =>
                  sum +
                  (session.divisions?.find((d) => d.group === b.group)
                    ?.minutes || timing.minutes) +
                  timing.change,
                0,
              )}{" "}
              min scheduled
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

function NameParts({ values, change }) {
  return (
    <details className="name-parts">
      <summary>Optional name parts</summary>
      <p>
        When both parts are filled in, the court can show them in the order
        selected in Session settings.
      </p>
      <label>
        Given name
        <input
          value={values.given || ""}
          onChange={(e) => change("given", e.target.value)}
        />
      </label>
      <label>
        Family name
        <input
          value={values.family || ""}
          onChange={(e) => change("family", e.target.value)}
        />
      </label>
    </details>
  );
}

function Register({ group, submit }) {
  const [mode, setMode] = useState("one");
  const [single, setSingle] = useState({});
  const [dojo, setDojo] = useState("");
  const [paste, setPaste] = useState("");
  const [separator, setSeparator] = useState("");
  const [order, setOrder] = useState("as-written");
  const [feedback, setFeedback] = useState("");
  const input = useRef(null);
  const one = mode === "one";
  const containsComma = hasListComma(paste);
  const needsSeparator = !one && containsComma && !separator;
  const people =
    one || needsSeparator ? [] : previewPeople(paste, separator, order);
  const name = single.name?.trim();
  const count = one ? Number(Boolean(name)) : people.length;
  function selectMode(value) {
    setMode(value);
    setFeedback("");
  }
  function change(key, value) {
    setSingle((prev) => ({ ...prev, [key]: value }));
  }
  async function add(e) {
    e.preventDefault();
    if (!count) return;
    const entrants = one
      ? {
          names: [name],
          given: single.given || "",
          family: single.family || "",
        }
      : { people };
    if (
      await submit({
        action: "register",
        group,
        dojo: dojo.trim(),
        ...entrants,
      })
    ) {
      setFeedback(
        `Added ${one ? name : count + (count === 1 ? " competitor" : " competitors")} to ${group}.`,
      );
      if (one) setSingle({});
      else {
        setPaste("");
        setSeparator("");
        setOrder("as-written");
      }
      requestAnimationFrame(() => input.current?.focus());
    }
  }
  return (
    <>
      <div className="entry-tabs" role="tablist" aria-label="Entry method">
        {[
          ["one", "Add one"],
          ["paste", "Add a list"],
        ].map(([value, label]) => (
          <button
            type="button"
            key={value}
            id={`entry-tab-${value}`}
            role="tab"
            aria-selected={mode === value}
            aria-controls={`entry-panel-${value}`}
            tabIndex={mode === value ? 0 : -1}
            onClick={() => selectMode(value)}
            onKeyDown={(event) => {
              let next;
              switch (event.key) {
                case "ArrowLeft":
                case "ArrowRight":
                  next = value === "one" ? "paste" : "one";
                  break;
                case "Home":
                  next = "one";
                  break;
                case "End":
                  next = "paste";
                  break;
                default:
                  return;
              }
              event.preventDefault();
              selectMode(next);
              document.getElementById(`entry-tab-${next}`).focus();
            }}
          >
            {label}
          </button>
        ))}
      </div>
      {["one", "paste"].map((value) => (
        <div
          key={value}
          id={`entry-panel-${value}`}
          role="tabpanel"
          aria-labelledby={`entry-tab-${value}`}
          hidden={mode !== value}
        >
          {mode === value && (
            <form onSubmit={add}>
              {one ? (
                <>
                  <label>
                    Name as entered
                    <input
                      required
                      ref={input}
                      value={single.name || ""}
                      onChange={(e) => change("name", e.target.value)}
                    />
                  </label>
                  <NameParts values={single} change={change} />
                </>
              ) : (
                <>
                  <p>
                    Type or paste one name per line or separate names with
                    commas. Choose line breaks to keep names such as “Family,
                    Given” together.
                  </p>
                  <label>
                    Names
                    <textarea
                      ref={input}
                      rows={4}
                      placeholder="Type or paste names here"
                      value={paste}
                      onChange={(e) => setPaste(e.target.value)}
                    />
                  </label>
                  <label>
                    Separate names by
                    <select
                      value={separator}
                      onChange={(e) => setSeparator(e.target.value)}
                    >
                      <option value="">
                        {" "}
                        {containsComma
                          ? "Choose how to read commas"
                          : "Line breaks"}{" "}
                      </option>
                      <option value="lines">
                        Line breaks (keep commas in names)
                      </option>
                      <option value="commas">Commas and line breaks</option>
                    </select>
                  </label>
                  <label>
                    Name order in this list
                    <select
                      value={order}
                      onChange={(e) => setOrder(e.target.value)}
                    >
                      <option value="as-written">Full names only</option>
                      <option value="family-first">Family name first</option>
                      <option value="given-first">Given name first</option>
                    </select>
                  </label>
                  <p className="entry-hint">
                    Choose the order used in your source. For multi-word parts,
                    paste two spreadsheet columns. Names without a clear split
                    stay whole.
                  </p>
                  <h3>
                    Preview · {count}{" "}
                    {count === 1 ? "competitor" : "competitors"}
                  </h3>
                  {needsSeparator && (
                    <p>Choose how to read commas to see the preview.</p>
                  )}
                  {count > 0 && (
                    <ol className="entry-preview">
                      {people.map((person, i) => (
                        <li key={i}>
                          {person.name}
                          <small>
                            {person.family && person.given
                              ? `Family: ${person.family} · Given: ${person.given}`
                              : "Full name only"}
                          </small>
                        </li>
                      ))}
                    </ol>
                  )}
                </>
              )}
              <label>
                {one ? "Dojo (optional)" : "Dojo for this list (optional)"}
                <input value={dojo} onChange={(e) => setDojo(e.target.value)} />
              </label>
              <button className="primary" disabled={!count}>
                {one ? "Add competitor" : `Add ${count} to ${group}`}
              </button>
            </form>
          )}
        </div>
      ))}
      <p role="status">{feedback}</p>
    </>
  );
}

export default function Preparation({
  session,
  act,
  group,
  onGroupChange,
  onViewDraw,
  onPlanDivision,
  onStartBout,
}) {
  const roster = session.roster || [];
  const groups = session.divisions?.map((d) => d.group) || [
    "Juniors",
    "Adults",
  ];
  const [showAll, setShowAll] = useState(false);
  const [editing, setEditing] = useState("");

  async function submit(data) {
    try {
      await act(data);
      return true;
    } catch {
      return false;
    }
  }

  return (
    <div className="club-prep">
      <section>
        <div className="registration-heading">
          <h2>Add competitors</h2>
          {onStartBout && (
            <button type="button" className="quick-link" onClick={onStartBout}>
              Start a bout
            </button>
          )}
        </div>
        <GroupSelect groups={groups} value={group} onChange={onGroupChange} />
        <Register group={group} submit={submit} />
      </section>
      <section>
        <h2>Registered competitors</h2>
        <label className="all-divisions">
          <input
            type="checkbox"
            checked={showAll}
            onChange={(e) => setShowAll(e.target.checked)}
          />
          Show all divisions
        </label>
        {(showAll ? groups : [group]).map((division) => {
          const people = roster.filter((p) => p.group === division);
          const saved = session.activities?.some((a) => a.group === division);
          return (
            <div key={division} className="prep-group">
              <h3>
                {division} <small>({people.length})</small>
              </h3>
              {people.length === 0 && <p>No competitors yet.</p>}
              {people.map((p) =>
                editing === p.id ? (
                  <EditPerson
                    key={p.id}
                    person={p}
                    groups={groups}
                    session={session}
                    roster={roster}
                    submit={submit}
                    close={() => setEditing("")}
                    timing={{ ...defaultTiming, ...session.timing }}
                  />
                ) : (
                  <button
                    key={p.id}
                    className="prep-row"
                    type="button"
                    onClick={() => setEditing(p.id)}
                  >
                    <span>
                      {entrantLabel(p, roster)}
                      {p.dojo &&
                        !roster.some(
                          (q) =>
                            q.id !== p.id && displayName(q) === displayName(p),
                        ) && <small> · {p.dojo}</small>}
                    </span>
                    <small>
                      {statuses[p.status] || "Ready"} ·{" "}
                      {session.options?.[p.id]?.length
                        ? "Edit / place late arrival"
                        : "Edit"}
                    </small>
                  </button>
                ),
              )}
              <Absences session={session} submit={submit} people={people} />
              {saved ? (
                <button type="button" onClick={() => onViewDraw(division)}>
                  View draw
                </button>
              ) : (
                <button type="button" onClick={() => onPlanDivision(division)}>
                  Plan division
                </button>
              )}
            </div>
          );
        })}
      </section>
    </div>
  );
}
