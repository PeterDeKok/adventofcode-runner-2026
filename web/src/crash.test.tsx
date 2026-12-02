// The test setup has no DOM (node environment), so React's own catching is
// not exercised here; what it hands over is: getDerivedStateFromError's
// state, and the fallback render() makes from it.
import { describe, expect, it } from "vitest";
import type { ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { CrashScreen, ErrorBoundary } from "./crash";

function crashed(props: { section?: string }, error: unknown): string {
  const b = new ErrorBoundary(props);
  b.state = { ...b.state, ...ErrorBoundary.getDerivedStateFromError(error) };
  return renderToStaticMarkup(b.render() as ReactElement);
}

describe("ErrorBoundary", () => {
  it("renders its children while nothing threw", () => {
    const b = new ErrorBoundary({ children: <p>invented child</p> });
    expect(renderToStaticMarkup(b.render() as ReactElement)).toBe("<p>invented child</p>");
  });

  it("shows the whole-page crash screen with the message and the stack", () => {
    const html = crashed({}, new TypeError("invented is undefined"));
    expect(html).toContain("The dashboard crashed");
    expect(html).toContain("TypeError: invented is undefined");
    expect(html).toContain("js stack");
    expect(html).toContain("[reload]");
    expect(html).toContain("[copy]");
    expect(html).toContain('role="alert"');
  });

  it("keeps a section's crash to the section, with a retry", () => {
    const html = crashed({ section: "day view" }, new Error("invented"));
    expect(html).toContain("The day view crashed:");
    expect(html).toContain("[retry]");
    expect(html).not.toContain("The dashboard crashed");
  });

  it("survives throws that are not errors", () => {
    expect(crashed({}, "a thrown string")).toContain("a thrown string");
    expect(crashed({}, undefined)).toContain("thrown: undefined");
    expect(crashed({}, null)).toContain("thrown: null");
  });
});

describe("CrashScreen", () => {
  it("shows the component stack and the version", () => {
    const html = renderToStaticMarkup(
      <CrashScreen message="boom" componentStack={"\n    at Story\n    at App"} stack="Story@app.js:1:1" version="aoc v0.0.0-invented"
        sent="sent" copied="" onCopy={() => {}} onReload={() => {}} />,
    );
    expect(html).toContain("component stack");
    expect(html).toContain("    at Story\n    at App");
    expect(html).toContain("aoc v0.0.0-invented");
    expect(html).toContain("journalctl --user -u aoc-daemon");
  });
});
