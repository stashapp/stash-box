import { describe, expect, it } from "vitest";
import { getSafeRedirect } from "../url";

describe("getSafeRedirect", () => {
  const { origin, href } = window.location;

  it.each([
    "/scenes/123?filter=a%26b#details",
    `${origin}/performers/123`,
    `${origin}//example.org/path`,
    "/scenes/..//example.org/path",
  ])("keeps %s on the original origin during navigation", (redirect) => {
    const destination = new URL(getSafeRedirect(redirect), href);
    expect(destination.origin).toBe(origin);
    expect(destination.href).toBe(new URL(redirect, origin).href);
  });

  it.each([
    null,
    "",
    "https://[",
    "https://example.org/",
    "//example.org/",
    "javascript:void(0)",
    "data:text/plain,hello",
    `blob:${origin}/id`,
  ])("falls back to the home page for %s", (redirect) => {
    expect(getSafeRedirect(redirect)).toBe("/");
  });
});
