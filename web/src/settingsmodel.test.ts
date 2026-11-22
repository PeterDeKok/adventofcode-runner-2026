import { describe, expect, it } from "vitest";
import type { Setting } from "./api";
import { changes, move, rows, shown } from "./settingsmodel";

const f = (key: string, section: string, extra: Partial<Setting> = {}): Setting =>
  ({ key, section, title: key, help: "", kind: "text", value: "", display: "", ...extra });

describe("settings model", () => {
  const fields = [
    f("contact", "You", { value: "me@x", display: "me@x" }),
    f("repo", "Solutions", { cliOnly: true, value: "~/aoc", display: "~/aoc" }),
    f("lang", "Solutions", { kind: "choice", value: "go", display: "go", options: [{ Value: "go", Label: "go", Help: "" }, { Value: "node", Label: "node", Help: "" }] }),
    f("cookie", "Session cookie", { kind: "secret", display: "stored" }),
  ];
  it("groups by section and skips headings when moving", () => {
    const rs = rows(fields);
    expect(rs.map((r) => ("heading" in r ? `#${r.heading}` : r.field.key))).toEqual(
      ["#You", "contact", "#Solutions", "repo", "lang", "#Session cookie", "cookie"]);
    expect(move(rs, 1, 1)).toBe(3);
    expect(move(rs, 1, -1)).toBe(6); // wraps, past the heading
  });
  it("shows drafts and sends only real changes", () => {
    const draft = { contact: "me@x", lang: "node", cookie: "abcd", repo: "/elsewhere" };
    expect(shown(fields[2], draft)).toBe("node");
    expect(shown(fields[3], draft)).toBe("new, 4 characters");
    expect(shown(fields[3], {})).toBe("stored");
    expect(changes(fields, draft)).toEqual({ lang: "node", cookie: "abcd" }); // contact unchanged, repo CLI-only
    expect(changes(fields, { cookie: "" })).toEqual({});
  });
});
