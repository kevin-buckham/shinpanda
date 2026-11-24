export function pasteNames(text, separator = "lines") {
  return text
    .split(separator === "commas" ? /[,\r\n]+/ : /[\r\n]+/)
    .map((name) => name.trim())
    .filter(Boolean);
}
