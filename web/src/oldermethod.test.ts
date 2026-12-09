import { describe, expect, it } from "vitest";
import { OLDER_METHOD, olderTotal } from "./oldermethod";

describe("older-method mark on the header total", () => {
  it("marks the total when a part's time is a benchmark of an older method", () => {
    const m = olderTotal([{ older_method: false }, { older_method: true }, {}]);
    expect(m).toEqual({ mark: "°", title: `1 part's time: ${OLDER_METHOD}` });
    expect(olderTotal([{ older_method: true }, { older_method: true }])?.title).toBe(`2 parts' times: ${OLDER_METHOD}`);
  });
  it("has nothing to say when every benchmark is of the current method", () => {
    expect(olderTotal([{}, { older_method: false }])).toBeNull();
    expect(olderTotal([])).toBeNull();
  });
});
