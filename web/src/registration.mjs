const listComma = /[,、，]/;

export function hasListComma(text) {
  return listComma.test(text);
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
