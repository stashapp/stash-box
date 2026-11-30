import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { BirthplaceSelect } from "../BirthplaceSelect";

afterEach(() => {
  vi.unstubAllGlobals();
});

it("groups geographic results from local to national and omits institutions", async () => {
  const fetchMock = vi
    .fn<typeof fetch>()
    .mockResolvedValueOnce(
      Response.json({
        query: {
          pages: [
            { title: "Q15180", index: 1 },
            { title: "Q1697", index: 2 },
            { title: "Q649", index: 3 },
            { title: "Q4872", index: 4 },
            { title: "Q1472245", index: 5 },
          ],
        },
      }),
    )
    .mockResolvedValueOnce(
      Response.json({
        entities: {
          Q649: {
            labels: { en: { value: "Moscow" } },
            descriptions: {
              en: { value: "capital and most populous city of Russia" },
            },
          },
          Q1697: {
            labels: { en: { value: "Moscow Oblast" } },
            descriptions: {
              en: { value: "administrative division in central Russia" },
            },
          },
          Q15180: {
            labels: { en: { value: "Soviet Union" } },
            descriptions: { en: { value: "former country in Eurasia" } },
          },
          Q4872: {
            labels: { en: { value: "Pushkin Museum of Fine Arts" } },
            descriptions: { en: { value: "museum of European art in Moscow" } },
          },
          Q1472245: {
            labels: {
              en: { value: "Bauman Moscow State Technical University" },
            },
            descriptions: {
              en: { value: "public technical university located in Moscow" },
            },
          },
        },
      }),
    );
  vi.stubGlobal("fetch", fetchMock);
  const onChange = vi.fn();
  render(
    <BirthplaceSelect invalid={false} onBlur={() => {}} onChange={onChange} />,
  );

  const user = userEvent.setup();
  await user.type(screen.getByRole("combobox"), "Moscow");
  const option = await screen.findByRole(
    "option",
    { name: /^Moscow capital/ },
    { timeout: 3_000 },
  );
  expect(screen.getAllByRole("option")).toEqual([
    option,
    screen.getByRole("option", { name: /Moscow Oblast/ }),
    screen.getByRole("option", { name: /Soviet Union/ }),
  ]);
  await user.click(option);

  expect(onChange).toHaveBeenCalledWith("Q649");
  expect(fetchMock).toHaveBeenCalledTimes(2);
  const search = new URL(String(fetchMock.mock.calls[0][0]));
  expect(search.searchParams.get("origin")).toBe("*");
  expect(search.searchParams.get("gsrsearch")).toContain(
    "haswbstatement:P1566",
  );
  expect(search.searchParams.get("gsrsearch")).toContain(
    "-haswbstatement:P31=Q5",
  );
});

it("accepts a pasted QID without making a Wikidata request", async () => {
  const fetchMock = vi.fn();
  vi.stubGlobal("fetch", fetchMock);
  const onChange = vi.fn();
  render(
    <BirthplaceSelect invalid={false} onBlur={() => {}} onChange={onChange} />,
  );

  const user = userEvent.setup();
  await user.type(screen.getByRole("combobox"), "q35775");
  await user.click(await screen.findByRole("option", { name: "Q35775" }));

  expect(onChange).toHaveBeenCalledWith("Q35775");
  expect(fetchMock).not.toHaveBeenCalled();
});
