import test from "node:test";
import assert from "node:assert/strict";
import { hasListComma, pasteNames, previewPeople } from "./registration.mjs";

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
