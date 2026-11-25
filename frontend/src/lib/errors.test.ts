import { describe, expect, it } from "vitest";
import { errorCode, errorDetail, errorKey } from "./errors";

describe("errors", () => {
  it("lê o código do cause gerado pelo backend", () => {
    const err = Object.assign(new Error("x"), { cause: { code: "invalid_argument", message: "tema" } });
    expect(errorCode(err)).toBe("invalid_argument");
    expect(errorKey(err)).toBe("error.invalid_argument");
    expect(errorDetail(err)).toBe("tema");
  });

  it("cancelamento do frontend", () => {
    expect(errorCode(Object.assign(new Error("c"), { name: "CancelError" }))).toBe("canceled");
  });

  it("código desconhecido ou erro comum", () => {
    expect(errorCode(Object.assign(new Error("x"), { cause: { code: "outro" } }))).toBe("unknown");
    expect(errorCode("texto")).toBe("unknown");
    expect(errorDetail(new Error("boom"))).toBe("boom");
  });
});
