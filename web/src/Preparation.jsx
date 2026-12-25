import Absences from "./Absences";
import React, { useContext, useRef, useState } from "react";
import { OperatorContext } from "./Court";
import { shouldRequireOperator } from "./operator.mjs";
import {
  defaultTiming,
  displayName,
  entrantLabel,
} from "./preparation-model.mjs";
import "./preparation.css";

import {
  hasListComma,
  parseRosterTable,
  previewPeople,
} from "./registration.mjs";

const statuses = {
  ready: "Ready",
  waiting: "Temporarily away",
  withdrawn: "Withdrawn",
};

const shortStatuses = {
  ready: "Ready",
  waiting: "Away",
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

function LatePlacementCard({ person, roster, options, submit, onDismiss }) {
  const [choice, setChoice] = useState(options.length === 1 ? "0" : "");
  const [opponent, setOpponent] = useState("");
  const selected = choice === "" ? null : options[Number(choice)];
  const needsOpponent =
    selected?.kind?.includes("friendly") && !selected.opponent_id;

  return (
    <aside className="late-callout" role="region" aria-label="Place late arrival">
      <h4>Place late arrival: {entrantLabel(person, roster)}</h4>
      <p className="muted">
        {options[0]?.group} already has a draw.
      </p>
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          if (!selected) return;
          if (
            await submit({
              action: "late",
              entrantID: person.id,
              group: selected.group,
              option: selected,
              opponentID: opponent || selected.opponent_id || "",
            })
          ) {
            onDismiss();
          }
        }}
      >
        <label>
          Placement option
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
        {needsOpponent && (
          <label>
            Friendly opponent
            <select
              value={opponent}
              required
              onChange={(e) => setOpponent(e.target.value)}
            >
              <option value="">Choose opponent</option>
              {roster
                .filter((p) => p.id !== person.id && p.status !== "withdrawn")
                .map((p) => (
                  <option key={p.id} value={p.id}>
                    {entrantLabel(p, roster)}
                  </option>
                ))}
            </select>
          </label>
        )}
        <div className="buttons">
          <button className="primary" disabled={choice === ""}>
            Place now
          </button>
          <button type="button" onClick={onDismiss}>
            Later
          </button>
        </div>
      </form>
    </aside>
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
            Name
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
          <div className="triage-preview">
            <strong>
              {bouts.length} future {bouts.length === 1 ? "bout" : "bouts"} ·{" "}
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
            {draft.status === "waiting" && (
              <p>Upcoming bouts will be skipped until marked Ready.</p>
            )}
            {draft.status === "withdrawn" && (
              <p>
                After saving, revise remaining bouts to byes or remove from pool
                standings.
              </p>
            )}
          </div>
        )}
        <div className="prep-actions">
          <button className="primary">Save</button>
          <button type="button" onClick={close}>
            Cancel
          </button>
        </div>
      </form>
      {person.injuryHold && (
        <ClearInjuryBox person={person} submit={submit} onCleared={close} />
      )}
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
          <button disabled={choice === ""}>Place now</button>
        </form>
      )}
    </div>
  );
}

function ClearInjuryBox({ person, submit, onCleared }) {
  const { operatorName, attributionPolicy, openOperatorSignIn } =
    useContext(OperatorContext);
  const [confirming, setConfirming] = useState(false);
  return (
    <div className="swap-confirm-card" role="region" aria-label="Injury hold">
      <strong>Injury hold (Kiken)</strong>
      <p className="muted">
        {person.name} is injured and can’t fight until a medic clears them.
      </p>
      {confirming ? (
        <div className="buttons">
          <small>
            Confirm medical clearance for <strong>{person.name}</strong>?
          </small>
          <button
            type="button"
            className="primary"
            onClick={async () => {
              if (
                shouldRequireOperator(attributionPolicy, true) &&
                !(operatorName || "").trim()
              ) {
                openOperatorSignIn();
                return;
              }
              const ok = await submit({
                action: "clear-injury",
                entrantID: person.id,
                injuryMatchID: person.injuryMatchID,
                injuryEvent: person.injuryEvent,
                initials: operatorName || "",
              });
              if (ok) {
                setConfirming(false);
                if (onCleared) onCleared();
              }
            }}
          >
            Confirm clearance
          </button>
          <button type="button" onClick={() => setConfirming(false)}>
            Cancel
          </button>
        </div>
      ) : (
        <button
          type="button"
          className="primary"
          onClick={() => setConfirming(true)}
        >
          Medic has cleared {person.name}
        </button>
      )}
    </div>
  );
}

function NameParts({ values, change }) {
  return (
    <details className="name-parts">
      <summary>Given / family name (optional)</summary>
      <p className="muted">
        Used when a custom name order is set in Session settings.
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

function Register({ group, groups = [], roster = [], submit, onRegistered }) {
  const [mode, setMode] = useState("one");
  const [single, setSingle] = useState({});
  const [dojo, setDojo] = useState("");
  const [paste, setPaste] = useState("");
  const [separator, setSeparator] = useState("");
  const [order, setOrder] = useState("as-written");
  const [feedback, setFeedback] = useState("");
  const input = useRef(null);
  const one = mode === "one";

  const autoTable = !one
    ? parseRosterTable(paste)
    : { isTable: false, people: [], skippedRows: 0, unterminatedQuote: false };
  const isTable = !one && (autoTable.isTable || separator === "columns");
  const tableResult = isTable
    ? autoTable.isTable
      ? autoTable
      : parseRosterTable(paste, { forceColumns: true })
    : null;
  const hasTabs = !one && paste.includes("\t");
  const containsComma = !isTable && hasListComma(paste);
  const needsSeparator = !one && !isTable && containsComma && !separator;
  const people = one
    ? []
    : isTable
      ? tableResult.people
      : needsSeparator
        ? []
        : previewPeople(paste, separator, order);
  const name = single.name?.trim();
  const count = one ? Number(Boolean(name)) : people.length;

  // Detect duplicate names, case-insensitive division counts, and reserved Team 1/2 names.
  const existingNames = new Set(
    roster.map((p) => (p.name || "").trim().toLowerCase()).filter(Boolean),
  );
  const previewNameCounts = new Map();
  for (const p of people) {
    const k = (p.name || "").trim().toLowerCase();
    if (k) previewNameCounts.set(k, (previewNameCounts.get(k) || 0) + 1);
  }
  const existingGroupMap = new Map(groups.map((g) => [g.toLowerCase(), g]));
  const targetGroupMap = new Map();
  const newDivisionMap = new Map();
  const reservedRows = [];
  people.forEach((p, idx) => {
    const rawG = (p.group || group || "").trim();
    if (!rawG) return;
    const key = rawG.toLowerCase();
    if (/^team [12]$/.test(key)) {
      reservedRows.push(`Row ${idx + 1} (${p.name}): "${rawG}" is reserved for 5-a-side team training.`);
      return;
    }
    const canon = existingGroupMap.get(key) || newDivisionMap.get(key) || rawG;
    targetGroupMap.set(key, canon);
    if (!existingGroupMap.has(key) && !newDivisionMap.has(key)) {
      newDivisionMap.set(key, rawG);
    }
  });
  const targetGroups = [...targetGroupMap.values()];
  const newDivisionNames = [...newDivisionMap.values()];
  const skippedRows = tableResult?.skippedRows || 0;
  const unterminatedQuote = Boolean(tableResult?.unterminatedQuote);
  const hasTableBlocker = reservedRows.length > 0 || unterminatedQuote;

  function selectMode(value) {
    setMode(value);
    setFeedback("");
  }
  function change(key, value) {
    setSingle((prev) => ({ ...prev, [key]: value }));
  }
  function handleFileImport(e) {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      const text = String(reader.result || "");
      setPaste(text);
      const parsed = parseRosterTable(text);
      if (!parsed.isTable && (hasListComma(text) || text.includes("\t"))) {
        setSeparator("columns");
      } else {
        setSeparator("");
      }
      setFeedback("");
    };
    reader.readAsText(file);
    e.target.value = "";
  }
  async function add(e) {
    e.preventDefault();
    if (!count || (!one && hasTableBlocker)) return;
    const entrants = one
      ? {
          names: [name],
          given: single.given || "",
          family: single.family || "",
        }
      : { people };
    const detail = await submit({
      action: "register",
      group,
      dojo: dojo.trim(),
      ...entrants,
    });
    if (detail) {
      if (one) {
        setFeedback(`Added ${name} to ${group}.`);
      } else if (targetGroups.length > 1) {
        setFeedback(
          `Added ${count} competitors across ${targetGroups.length} divisions.`,
        );
      } else {
        const onlyGroup = targetGroups[0] || group;
        setFeedback(
          `Added ${count} ${count === 1 ? "competitor" : "competitors"} to ${onlyGroup}.`,
        );
      }
      if (onRegistered) onRegistered(detail);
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
                    Name
                    <input
                      required
                      ref={input}
                      placeholder="Type a name and press Enter"
                      value={single.name || ""}
                      onChange={(e) => change("name", e.target.value)}
                    />
                  </label>
                  <NameParts values={single} change={change} />
                </>
              ) : (
                <>
                  <div className="import-row">
                    <small className="muted">
                      Paste names (one per line) or spreadsheet columns (Name,
                      Dojo, Division).
                    </small>
                    <label className="import-file-btn">
                      Import CSV / TSV
                      <input
                        type="file"
                        accept=".csv,.tsv,.txt,text/csv,text/tab-separated-values,text/plain"
                        onChange={handleFileImport}
                      />
                    </label>
                  </div>
                  <label>
                    One name per line
                    <textarea
                      ref={input}
                      rows={5}
                      placeholder={
                        "Hana Sato\nLeo Park\nMaya Chen\n\nOr paste spreadsheet columns:\nName, Dojo, Division\nKenji Takahashi, UVIC, Adults"
                      }
                      value={paste}
                      onChange={(e) => setPaste(e.target.value)}
                    />
                  </label>
                  {(containsComma || hasTabs || separator === "columns") && !autoTable.isTable && (
                    <label>
                      {containsComma ? "Commas detected" : "Spreadsheet columns detected"}
                      <select
                        value={separator}
                        onChange={(e) => setSeparator(e.target.value)}
                      >
                        <option value="">
                          {containsComma
                            ? "Choose how to read commas"
                            : "Keep as plain names"}
                        </option>
                        <option value="columns">
                          Columns: Name, Dojo, Division
                        </option>
                        <option value="lines">
                          Keep inside names (“Family, Given”)
                        </option>
                        {containsComma && (
                          <option value="commas">
                            Split names on commas &amp; lines
                          </option>
                        )}
                      </select>
                    </label>
                  )}
                  {!isTable && (
                    <details className="name-parts">
                      <summary>Name order (optional)</summary>
                      <label>
                        Order in list
                        <select
                          value={order}
                          onChange={(e) => setOrder(e.target.value)}
                        >
                          <option value="as-written">Full names only</option>
                          <option value="family-first">Family name first</option>
                          <option value="given-first">Given name first</option>
                        </select>
                      </label>
                      <p className="entry-hint muted">
                        Paste two spreadsheet columns for multi-word parts.
                      </p>
                    </details>
                  )}
                  {paste.trim() !== "" && (
                    <>
                      <h3>
                        Preview · {count}{" "}
                        {count === 1 ? "competitor" : "competitors"}
                        {isTable && targetGroups.length > 1
                          ? ` · ${targetGroups.length} divisions`
                          : ""}
                      </h3>
                      {needsSeparator && (
                        <p>Choose how to read commas above to see the preview.</p>
                      )}
                      {unterminatedQuote && (
                        <p role="alert">
                          Unclosed quotation mark in pasted CSV — check quotes
                          before adding.
                        </p>
                      )}
                      {skippedRows > 0 && (
                        <p role="status" className="flag-notice">
                          Skipped {skippedRows}{" "}
                          {skippedRows === 1 ? "row" : "rows"} with a missing
                          competitor name.
                        </p>
                      )}
                      {reservedRows.map((msg) => (
                        <p key={msg} role="alert">
                          {msg}
                        </p>
                      ))}
                      {newDivisionNames.length > 0 && (
                        <p className="muted">
                          <small>
                            Will also create{" "}
                            {newDivisionNames.length === 1
                              ? "division"
                              : "divisions"}
                            : <strong>{newDivisionNames.join(", ")}</strong>.
                          </small>
                        </p>
                      )}
                      {count > 0 && isTable ? (
                        <table className="import-preview-table">
                          <thead>
                            <tr>
                              <th>Name</th>
                              <th>Dojo</th>
                              <th>Division</th>
                            </tr>
                          </thead>
                          <tbody>
                            {people.map((person, i) => {
                              const key = person.name.trim().toLowerCase();
                              const isDup =
                                existingNames.has(key) ||
                                (previewNameCounts.get(key) || 0) > 1;
                              return (
                                <tr key={i}>
                                  <td>
                                    {person.name}
                                    {isDup && (
                                      <span className="dup-warn-pill">
                                        Duplicate name
                                      </span>
                                    )}
                                  </td>
                                  <td>{person.dojo || dojo.trim() || "—"}</td>
                                  <td>{person.group || group}</td>
                                </tr>
                              );
                            })}
                          </tbody>
                        </table>
                      ) : (
                        count > 0 && (
                          <ol className="entry-preview">
                            {people.map((person, i) => {
                              const key = person.name.trim().toLowerCase();
                              const isDup =
                                existingNames.has(key) ||
                                (previewNameCounts.get(key) || 0) > 1;
                              return (
                                <li key={i}>
                                  {person.name}
                                  {isDup && (
                                    <span className="dup-warn-pill">
                                      Duplicate name
                                    </span>
                                  )}
                                  {person.family && person.given && (
                                    <small>
                                      {" "}
                                      · Family: {person.family} · Given:{" "}
                                      {person.given}
                                    </small>
                                  )}
                                </li>
                              );
                            })}
                          </ol>
                        )
                      )}
                    </>
                  )}
                </>
              )}
              <label>
                {isTable ? "Default dojo (for blank rows)" : "Dojo (optional)"}
                <input value={dojo} onChange={(e) => setDojo(e.target.value)} />
              </label>
              <button
                className="primary"
                disabled={!count || (!one && hasTableBlocker)}
              >
                {one
                  ? "Add competitor"
                  : count > 0
                    ? targetGroups.length > 1
                      ? `Add ${count} competitors (${targetGroups.length} divisions)`
                      : `Add ${count} to ${targetGroups[0] || group}`
                    : `Add competitors to ${group}`}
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
  const { operatorName, attributionPolicy, openOperatorSignIn } =
    useContext(OperatorContext);
  const roster = session.roster || [];
  const groups = session.divisions?.map((d) => d.group) || [
    "Juniors",
    "Adults",
  ];
  const [showAll, setShowAll] = useState(false);
  const [editing, setEditing] = useState("");
  const [confirmClearID, setConfirmClearID] = useState("");
  const [filter, setFilter] = useState("");
  const [pendingLateIDs, setPendingLateIDs] = useState([]);
  const query = filter.trim().toLowerCase();

  async function submit(data) {
    try {
      return await act(data);
    } catch {
      return null;
    }
  }

  function handleRegistered(detail) {
    const prevIDs = new Set(roster.map((p) => p.id));
    const newlyAddedWithOptions = (detail.roster || [])
      .filter((p) => !prevIDs.has(p.id) && detail.options?.[p.id]?.length > 0)
      .map((p) => p.id);
    if (newlyAddedWithOptions.length > 0) {
      setPendingLateIDs((cur) => [
        ...new Set([...cur, ...newlyAddedWithOptions]),
      ]);
    }
  }

  const activeLateCards = pendingLateIDs
    .map((id) => ({
      person: roster.find((p) => p.id === id),
      options: session.options?.[id] || [],
    }))
    .filter((item) => item.person && item.options.length > 0);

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
        {activeLateCards.map(({ person, options }) => (
          <LatePlacementCard
            key={person.id}
            person={person}
            roster={roster}
            options={options}
            submit={submit}
            onDismiss={() =>
              setPendingLateIDs((cur) => cur.filter((id) => id !== person.id))
            }
          />
        ))}
        <Register
          group={group}
          groups={groups}
          roster={roster}
          submit={submit}
          onRegistered={handleRegistered}
        />
      </section>
      <section>
        <h2>Registered competitors</h2>
        <div className="roster-tools">
          <label className="all-divisions">
            <input
              type="checkbox"
              checked={showAll || Boolean(query)}
              disabled={Boolean(query)}
              onChange={(e) => setShowAll(e.target.checked)}
            />
            Show all divisions
          </label>
          {roster.length >= 8 && (
            <input
              type="search"
              className="roster-search"
              aria-label="Filter registered competitors"
              placeholder="Filter name or dojo…"
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
            />
          )}
        </div>
        {query &&
          !roster.some(
            (p) =>
              entrantLabel(p, roster).toLowerCase().includes(query) ||
              (p.dojo || "").toLowerCase().includes(query),
          ) && <p className="muted">No matching competitors.</p>}
        {(showAll || query ? groups : [group]).map((division) => {
          const divisionPeople = roster.filter((p) => p.group === division);
          const people = query
            ? divisionPeople.filter(
                (p) =>
                  entrantLabel(p, roster).toLowerCase().includes(query) ||
                  (p.dojo || "").toLowerCase().includes(query),
              )
            : divisionPeople;
          if (query && people.length === 0) return null;
          const saved = session.activities?.some((a) => a.group === division);
          return (
            <div key={division} className="prep-group">
              <h3>
                {division}{" "}
                <small>
                  ({query ? `${people.length}/${divisionPeople.length}` : people.length})
                </small>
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
                  <div key={p.id} className="prep-row-wrap">
                    <button
                      className="prep-row"
                      type="button"
                      onClick={() => setEditing(p.id)}
                    >
                      <span>
                        {entrantLabel(p, roster)}
                        {p.dojo &&
                          !roster.some(
                            (q) =>
                              q.id !== p.id &&
                              displayName(q) === displayName(p),
                          ) && <small> · {p.dojo}</small>}
                      </span>
                      <small>
                        {p.injuryHold ? (
                          <span className="injury-pill">Injury hold</span>
                        ) : (
                          shortStatuses[p.status] || "Ready"
                        )}{" "}
                        ·{" "}
                        {session.options?.[p.id]?.length
                          ? "Place late arrival"
                          : "Edit"}
                      </small>
                    </button>
                    {p.injuryHold && (
                      <div className="row spread">
                        <small className="muted">
                          {confirmClearID === p.id
                            ? `Confirm medical clearance for ${p.name}? They will be allowed to fight again.`
                            : `${p.name} is injured and can’t fight until a medic clears them.`}
                        </small>
                        {confirmClearID === p.id ? (
                          <div className="buttons">
                            <button
                              type="button"
                              className="primary"
                              onClick={async () => {
                                if (
                                  shouldRequireOperator(
                                    attributionPolicy,
                                    true,
                                  ) &&
                                  !(operatorName || "").trim()
                                ) {
                                  openOperatorSignIn();
                                  return;
                                }
                                const ok = await submit({
                                  action: "clear-injury",
                                  entrantID: p.id,
                                  injuryMatchID: p.injuryMatchID,
                                  injuryEvent: p.injuryEvent,
                                  initials: operatorName || "",
                                });
                                if (ok) setConfirmClearID("");
                              }}
                            >
                              Confirm clearance
                            </button>
                            <button
                              type="button"
                              onClick={() => setConfirmClearID("")}
                            >
                              Cancel
                            </button>
                          </div>
                        ) : (
                          <button
                            type="button"
                            onClick={() => setConfirmClearID(p.id)}
                          >
                            Medic has cleared {p.name}
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                ),
              )}
              <Absences session={session} submit={submit} people={people} />
              {saved ? (
                <button type="button" onClick={() => onViewDraw(division)}>
                  View matches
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
