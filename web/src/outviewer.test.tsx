// The output viewer, rendered without a DOM (node environment): a screen
// of lines, never all of them.
import { describe, expect, it } from "vitest";
import { PERF_TIMEOUT_MS } from "./expectfast";
import { renderToStaticMarkup } from "react-dom/server";
import { LiveLog } from "./outview";
import { LINE_H, OutViewer } from "./outviewer";

describe("OutViewer", () => {
  it("draws a screenful of a million lines, coloured, with where it is and the tools", () => {
    const log = new LiveLog(Infinity, { schedule: () => undefined });
    let text = "";
    for (let i = 0; i < 1_000_000; i++) text += `\x1b[32mline ${i}\x1b[0m\n`;
    log.append(text);
    const html = renderToStaticMarkup(<OutViewer source={log} height={20 * LINE_H} />);
    const rows = html.match(/class="ol[^"]*"/g) ?? [];
    expect(rows.length).toBeLessThanOrEqual(22);
    expect(rows.length).toBeGreaterThanOrEqual(20);
    expect(html).toContain("line 0<");
    expect(html).not.toContain("line 500000<");
    expect(html).toContain("color:#98c379");
    expect(html).toContain("1–21 of 1,000,000 lines");
    expect(html).toContain("[start]");
    expect(html).toContain('aria-label="search the output"');
  }, PERF_TIMEOUT_MS); // no timed bound, but building a million lines is heavy

  it("is as short as its lines, marks stderr, fakes what it draws when asked", () => {
    const log = new LiveLog(Infinity, { schedule: () => undefined });
    log.append("out\n", "err\n");
    const html = renderToStaticMarkup(<OutViewer source={log} height={400} live mask={(l) => l.text.toUpperCase()} />);
    expect(html).toContain(`height:${2 * LINE_H + 2}px`);
    expect(html).toContain('class="ol err"');
    expect(html).toContain(">ERR<");
    expect(html).toContain("following");
    expect(renderToStaticMarkup(<OutViewer source={new LiveLog()} height={400} empty="(nothing was printed)" />)).toContain("(nothing was printed)");
  });
});
