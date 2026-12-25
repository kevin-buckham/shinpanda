import test from "node:test";
import assert from "node:assert/strict";
import {
  hasListComma,
  parseRosterTable,
  pasteNames,
  previewPeople,
} from "./registration.mjs";

test("batch order applies to explicit columns or two-part names, preserving the source", () => {
  const names = "山田　太郎\n森花\nde la Cruz\tAna María\nOne Two Three";
  assert.deepEqual(previewPeople(names, "lines", "family-first"), [
    { name: "山田　太郎", family: "山田", given: "太郎" },
    { name: "森花" },
    { name: "de la Cruz\tAna María", family: "de la Cruz", given: "Ana María" },
    { name: "One Two Three" },
  ]);
  assert.deepEqual(
    previewPeople("Taro Yamada,Jun Mori", "commas", "given-first")[0],
    { name: "Taro Yamada", given: "Taro", family: "Yamada" },
  );
  assert.deepEqual(
    previewPeople("de la Cruz, Ana María", "lines", "family-first")[0],
    { name: "de la Cruz, Ana María", family: "de la Cruz", given: "Ana María" },
  );
  assert.deepEqual(previewPeople("山田 太郎", "lines", "as-written"), [
    { name: "山田 太郎" },
  ]);
  assert.deepEqual(
    previewPeople("\tAna María\nvan Dyke\t", "lines", "family-first"),
    [{ name: "Ana María" }, { name: "van Dyke" }],
  );
});

test("kanji names retain their order and spacing until list separators are chosen", () => {
  const list = "山田　太郎、青木光，森 花";
  assert.equal(hasListComma(list), true);
  assert.deepEqual(pasteNames(list), [list]);
  assert.deepEqual(pasteNames(list, "commas"), [
    "山田　太郎",
    "青木光",
    "森 花",
  ]);
  assert.deepEqual(pasteNames("山田太郎\nTaro Yamada"), [
    "山田太郎",
    "Taro Yamada",
  ]);
});

test("preview preserves punctuation and order unless comma separation is chosen", () => {
  assert.deepEqual(pasteNames(" Birch, Fern\n\n  Rowan  "), [
    "Birch, Fern",
    "Rowan",
  ]);
  assert.deepEqual(pasteNames("Birch, Fern,\r\n Rowan", "commas"), [
    "Birch",
    "Fern",
    "Rowan",
  ]);
});

test("parseRosterTable parses CSV and TSV with headers, quotes, BOM, and 3-column pastes", () => {
  const csv =
    '\uFEFFName,Dojo,Division\n"Yamada, Taro",UVIC,Adults\n田中 健太,SFU,Juniors\nHannah Park,VKC,Kyu Open';
  const parsed = parseRosterTable(csv);
  assert.equal(parsed.isTable, true);
  assert.equal(parsed.hasHeader, true);
  assert.deepEqual(parsed.people, [
    { name: "Yamada, Taro", dojo: "UVIC", group: "Adults" },
    { name: "田中 健太", dojo: "SFU", group: "Juniors" },
    { name: "Hannah Park", dojo: "VKC", group: "Kyu Open" },
  ]);

  // Headerless 3-column tab paste (copy-paste from Excel / Google Sheets).
  const tsv = "Owen Reid\tSFU\tAdults\nMaya Chen\tUVIC\tJuniors";
  const parsedTSV = parseRosterTable(tsv);
  assert.equal(parsedTSV.isTable, true);
  assert.equal(parsedTSV.hasHeader, false);
  assert.deepEqual(parsedTSV.people, [
    { name: "Owen Reid", dojo: "SFU", group: "Adults" },
    { name: "Maya Chen", dojo: "UVIC", group: "Juniors" },
  ]);

  // Plain 2-column TSV ("Family\tGiven") stays a plain name list unless forced.
  assert.equal(parseRosterTable("de la Cruz\tAna María").isTable, false);

  // Forced CSV columns without header.
  const forced = parseRosterTable("Owen Reid,SFU,Adults\nMaya Chen,UVIC", {
    forceColumns: true,
  });
  assert.equal(forced.isTable, true);
  assert.deepEqual(forced.people, [
    { name: "Owen Reid", dojo: "SFU", group: "Adults" },
    { name: "Maya Chen", dojo: "UVIC" },
  ]);

  // Blank trailing cell in headerless TSV must NOT break table detection.
  const blankTrail = "Owen Reid\tSFU\tAdults\nMaya Chen\tUVIC\t";
  const parsedBlankTrail = parseRosterTable(blankTrail);
  assert.equal(parsedBlankTrail.isTable, true);
  assert.deepEqual(parsedBlankTrail.people, [
    { name: "Owen Reid", dojo: "SFU", group: "Adults" },
    { name: "Maya Chen", dojo: "UVIC" },
  ]);

  // Multiline quoted CSV field stays one competitor; Nafuda does not overwrite Name; missing-name row counted.
  const complexCSV =
    'Participant,Dojo,Division,Nafuda\n"Kenji\nTakahashi",UVIC,Adults,TAKAHASHI\n,SFU,Adults,NOBODY';
  const parsedComplex = parseRosterTable(complexCSV);
  assert.equal(parsedComplex.isTable, true);
  assert.equal(parsedComplex.skippedRows, 1);
  assert.equal(parsedComplex.unterminatedQuote, false);
  assert.deepEqual(parsedComplex.people, [
    { name: "Kenji Takahashi", dojo: "UVIC", group: "Adults" },
  ]);

  // Unterminated quote is explicitly flagged.
  const badQuote = 'Name,Dojo\n"Kenji,UVIC';
  assert.equal(parseRosterTable(badQuote).unterminatedQuote, true);
});
