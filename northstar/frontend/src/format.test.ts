import { describe, expect, it } from "vitest";
import { latency, quantity } from "./format";

describe("financial display", () => {
  it("keeps the original quantity precision while dropping insignificant zeros", () => {
    expect(quantity("0.000001000000")).toBe("0.000001");
    expect(quantity("100.000000000000")).toBe("100");
    expect(quantity(null)).toBe("—");
  });

  it("distinguishes missing latency from a measured zero", () => {
    expect(latency(null)).toBe("—");
    expect(latency(0)).toBe("0.0 ms");
  });
});
