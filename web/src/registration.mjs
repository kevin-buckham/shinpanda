const listComma = /[,、，]/;

export function hasListComma(text) {
  return listComma.test(text);
}

// RFC-4180 CSV parser supporting quoted commas, escaped quotes (""), and
// multiline quoted fields while flagging unterminated quotes explicitly.
function parseCSVRecords(text) {
  const rows = [];
  let row = [];
  let field = "";
  let inQuotes = false;

  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        field += ch;
      }
    } else if (ch === '"' && field.trim() === "") {
      field = "";
      inQuotes = true;
    } else if (ch === ",") {
      row.push(field.trim());
      field = "";
    } else if (ch === "\r" || ch === "\n") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      row.push(field.trim());
      if (row.some((cell) => cell !== "")) {
        rows.push(row);
      }
      row = [];
      field = "";
    } else {
      field += ch;
    }
  }
  row.push(field.trim());
  if (row.some((cell) => cell !== "")) {
    rows.push(row);
  }
  return { rows, unterminatedQuote: inQuotes };
}

function parseTSVRecords(text) {
  // Preserve trailing tabs on each line so blank trailing cells (e.g. "Maya\tUVIC\t")
  // keep their full column count.
  const rows = [];
  for (const line of text.split(/\r?\n/)) {
    if (line.trim() === "") continue;
    rows.push(line.split("\t").map((cell) => cell.trim()));
  }
  return { rows, unterminatedQuote: false };
}

function classifyHeaderCell(cell) {
  const norm = cell
    .replace(/^\uFEFF/, "")
    .trim()
    .toLowerCase()
    .replace(/[_-]+/g, " ");
  if (
    norm === "name" ||
    norm === "full name" ||
    norm === "competitor" ||
    norm === "competitor name" ||
    norm === "participant" ||
    norm === "entrant" ||
    norm === "player"
  ) {
    return "name";
  }
  if (norm === "nafuda") {
    return "nafuda";
  }
  if (
    norm === "dojo" ||
    norm === "club" ||
    norm === "affiliation" ||
    norm === "school" ||
    norm === "dojo code"
  ) {
    return "dojo";
  }
  if (
    norm === "division" ||
    norm === "group" ||
    norm === "category" ||
    norm === "event"
  ) {
    return "group";
  }
  if (
    norm === "given" ||
    norm === "given name" ||
    norm === "first" ||
    norm === "first name"
  ) {
    return "given";
  }
  if (
    norm === "family" ||
    norm === "family name" ||
    norm === "last" ||
    norm === "last name" ||
    norm === "surname"
  ) {
    return "family";
  }
  return "";
}

/**
 * Detects and parses multi-column spreadsheet/CSV roster text (Name, Dojo, Division,
 * and optional Given/Family columns). Returns { isTable: false } for ordinary single-column
 * name lists unless forceColumns is true.
 */
export function parseRosterTable(text, { forceColumns = false } = {}) {
  const cleaned = String(text || "").replace(/^\uFEFF/, "");
  if (cleaned.trim() === "") {
    return {
      isTable: false,
      hasHeader: false,
      people: [],
      skippedRows: 0,
      unterminatedQuote: false,
    };
  }

  const hasTabs = cleaned.includes("\t");
  const { rows, unterminatedQuote } = hasTabs
    ? parseTSVRecords(cleaned)
    : parseCSVRecords(cleaned);

  if (rows.length === 0) {
    return {
      isTable: false,
      hasHeader: false,
      people: [],
      skippedRows: 0,
      unterminatedQuote,
    };
  }

  const firstCells = rows[0];
  const rawHeaderKeys = firstCells.map(classifyHeaderCell);
  // Treat "nafuda" as the name column only when no explicit Name column is present,
  // and never let a second name-like column overwrite the first.
  const hasExplicitName = rawHeaderKeys.includes("name");
  let sawName = false;
  const headerKeys = rawHeaderKeys.map((k) => {
    if (k === "nafuda") {
      if (hasExplicitName || sawName) return "";
      sawName = true;
      return "name";
    }
    if (k === "name") {
      if (sawName) return "";
      sawName = true;
      return "name";
    }
    return k;
  });

  const recognizedHeaders = headerKeys.filter(Boolean);
  const hasNameHeader =
    headerKeys.includes("name") ||
    (headerKeys.includes("given") && headerKeys.includes("family"));
  const hasSingleColHeader =
    forceColumns && firstCells.length === 1 && headerKeys[0] === "name";
  const hasHeader =
    hasSingleColHeader ||
    (firstCells.length >= 2 && recognizedHeaders.length >= 2 && hasNameHeader);

  // Auto-detect headerless 3+ column tab-separated paste ("Name\tDojo\tDivision")
  // using the widest row so blank trailing cells do not break table detection.
  const maxCols = Math.max(...rows.map((r) => r.length));
  const isThreeColTSV = !hasHeader && hasTabs && maxCols >= 3;

  if (!hasHeader && !isThreeColTSV && !forceColumns) {
    return {
      isTable: false,
      hasHeader: false,
      people: [],
      skippedRows: 0,
      unterminatedQuote: false,
    };
  }

  const columns = hasHeader ? headerKeys : ["name", "dojo", "group"];
  const dataRows = hasHeader ? rows.slice(1) : rows;

  const people = [];
  let skippedRows = 0;
  for (const cells of dataRows) {
    const row = {};
    columns.forEach((key, idx) => {
      if (!key) return;
      const val = (cells[idx] || "").trim();
      if (val && !row[key]) row[key] = val;
    });
    if (!row.name && (row.given || row.family)) {
      row.name = [row.given, row.family].filter(Boolean).join(" ").trim();
    }
    if (!row.name) {
      if (cells.some((c) => c !== "")) skippedRows++;
      continue;
    }
    // Collapse embedded newlines inside multiline quoted names to a single space.
    const cleanName = row.name.replace(/\s*[\r\n]+\s*/g, " ").trim();
    const entry = { name: cleanName };
    if (row.given) entry.given = row.given.replace(/\s*[\r\n]+\s*/g, " ").trim();
    if (row.family) entry.family = row.family.replace(/\s*[\r\n]+\s*/g, " ").trim();
    if (row.dojo) entry.dojo = row.dojo.replace(/\s*[\r\n]+\s*/g, " ").trim();
    if (row.group) entry.group = row.group.replace(/\s*[\r\n]+\s*/g, " ").trim();
    people.push(entry);
  }

  return {
    isTable: true,
    hasHeader,
    people,
    skippedRows,
    unterminatedQuote,
  };
}

export function previewPeople(text, separator, order) {
  const lines = text.split(/[\r\n]+/);
  const rows =
    separator === "commas"
      ? lines.flatMap((line) => line.split(listComma))
      : lines;
  return rows
    .filter((row) => row.trim())
    .map((row) => {
      const name = row.trim();
      if (order !== "family-first" && order !== "given-first") return { name };

      // Spreadsheet columns and comma-delimited parts may contain spaces.
      const delimiter = row.includes("\t")
        ? "\t"
        : hasListComma(name)
          ? listComma
          : /\s+/u;
      const source = delimiter === "\t" ? row : name;
      const parts = source.split(delimiter).map((part) => part.trim());
      if (parts.length !== 2 || !parts[0] || !parts[1]) return { name };
      const [family, given] =
        order === "family-first" ? parts : [parts[1], parts[0]];
      return { name, family, given };
    });
}

export function pasteNames(text, separator = "lines") {
  return previewPeople(text, separator, "as-written").map(
    (person) => person.name,
  );
}
