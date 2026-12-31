import { describe, expect, it } from "vitest";
import { mergeStudioEditAliases } from "../aliases";

describe("mergeStudioEditAliases", () => {
  it("keeps unchanged target aliases and appends pending additions", () => {
    expect(
      mergeStudioEditAliases(["alt-a", "alt-b"], {
        added_aliases: ["new_alias"],
        removed_aliases: [],
      }),
    ).toEqual(["alt-a", "alt-b", "new_alias"]);
  });

  it("omits aliases removed by the pending edit", () => {
    expect(
      mergeStudioEditAliases(["alt-a", "alt-b"], {
        added_aliases: [],
        removed_aliases: ["alt-b"],
      }),
    ).toEqual(["alt-a"]);
  });

  it("handles additions and removals together", () => {
    expect(
      mergeStudioEditAliases(["alt-a", "alt-b"], {
        added_aliases: ["new_alias"],
        removed_aliases: ["alt-a"],
      }),
    ).toEqual(["alt-b", "new_alias"]);
  });

  it("preserves target and addition order while deduplicating", () => {
    expect(
      mergeStudioEditAliases(["alt-b", "alt-a", "alt-b"], {
        added_aliases: ["new_alias", "alt-a", "new_alias"],
        removed_aliases: [],
      }),
    ).toEqual(["alt-b", "alt-a", "new_alias"]);
  });

  it("re-adds an alias that is both removed and added, like the backend union", () => {
    expect(
      mergeStudioEditAliases(["alt-a", "alt-b"], {
        added_aliases: ["alt-b"],
        removed_aliases: ["alt-b"],
      }),
    ).toEqual(["alt-a", "alt-b"]);
  });

  it("keeps target aliases when the edit has no alias changes", () => {
    expect(mergeStudioEditAliases(["alt-a", "alt-b"], {})).toEqual([
      "alt-a",
      "alt-b",
    ]);
    expect(
      mergeStudioEditAliases(["alt-a"], {
        added_aliases: null,
        removed_aliases: null,
      }),
    ).toEqual(["alt-a"]);
  });

  it("handles additions and removals for merge edits", () => {
    expect(
      mergeStudioEditAliases(["source-alias"], {
        added_aliases: ["merged-alias"],
        removed_aliases: ["source-alias"],
      }),
    ).toEqual(["merged-alias"]);
  });

  it("handles create edits and missing target aliases", () => {
    expect(
      mergeStudioEditAliases(null, { added_aliases: ["new_alias"] }),
    ).toEqual(["new_alias"]);
    expect(mergeStudioEditAliases(undefined, {})).toEqual([]);
  });
});
