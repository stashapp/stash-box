import { act, fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";
import PerformerSearch from "../PerformerSearch";

const { query } = vi.hoisted(() => ({ query: vi.fn() }));
vi.mock("src/graphql", async (importOriginal) => ({
  ...(await importOriginal<typeof import("src/graphql")>()),
  usePerformers: query,
  usePerformer: () => ({}),
  useStudio: () => ({}),
}));
vi.mock("src/components/searchField", () => ({
  default: () => null,
  SearchType: { Performer: "performer" },
}));
vi.mock("src/components/studioSelect", () => ({ default: () => null }));

const showSearch = (search = "") =>
  render(
    <MemoryRouter
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
      initialEntries={[`/performers/search${search}`]}
    >
      <PerformerSearch />
    </MemoryRouter>,
  );

describe("performer search validation", () => {
  beforeEach(() => {
    query.mockReset();
    query.mockReturnValue({
      loading: false,
      data: { queryPerformers: { count: 0, performers: [] } },
    });
  });

  it.each([
    "abc",
    "0",
    "-1",
    "1.5",
    "99999999",
    "Infinity",
  ])("falls back to page one for page=%s", (page) => {
    showSearch(`?page=${page}`);
    expect(query.mock.lastCall?.[0].input.page).toBe(1);
  });

  it("keeps draft filters separate from result options until Search", () => {
    query.mockReturnValue({
      loading: false,
      data: { queryPerformers: { count: 75, performers: [] } },
    });
    showSearch("?height=165");
    const height = screen.getByLabelText("height");
    fireEvent.change(height, { target: { value: "170" } });
    fireEvent.change(screen.getByLabelText("Sort performers"), {
      target: { value: "BIRTHDATE" },
    });
    fireEvent.click(screen.getByLabelText("Sort descending"));
    fireEvent.click(screen.getByLabelText("Only favorites"));
    fireEvent.click(screen.getAllByText("2")[0]);
    expect(height).toHaveValue(170);
    const options = { sort: "BIRTHDATE", direction: "DESC", is_favorite: true };
    expect(query.mock.lastCall?.[0].input).toMatchObject({
      ...options,
      page: 2,
      height: { value: 165 },
    });
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(query.mock.lastCall?.[0].input).toMatchObject({
      ...options,
      page: 1,
      height: { value: 170 },
    });
  });

  it("hides the old count and pagination on failure but keeps the controls", () => {
    query.mockReturnValue({
      loading: false,
      data: { queryPerformers: { count: 75, performers: [] } },
    });
    showSearch();
    expect(screen.getByText("75 results")).toBeInTheDocument();
    query.mockReturnValue({ loading: false, error: new Error("Query failed") });
    fireEvent.click(screen.getByLabelText("Only favorites"));
    expect(screen.queryByText("75 results")).not.toBeInTheDocument();
    expect(screen.queryByText("2")).not.toBeInTheDocument();
    expect(screen.getByLabelText("Only favorites")).toBeChecked();
  });

  it.each([
    ["Eye color", "eye_color", "BLUE"],
    ["Hair color", "hair_color", "BLONDE"],
    ["Breast type", "breast_type", "NATURAL"],
  ])("disables %s for populated and unpopulated comparisons", (label, field, value) => {
    showSearch(`?${field}=${value}`);
    const select = screen.getByLabelText(label);
    expect(select).toHaveValue(value);
    fireEvent.click(screen.getByLabelText(`${label} comparison: equals`));
    fireEvent.click(
      screen.getByText("unpopulated", {
        selector: ".dropdown-menu.show .dropdown-item",
      }),
    );
    expect(select).toBeDisabled();
    expect(select).toHaveValue("");
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(query.mock.lastCall?.[0].input[field]).toEqual({
      modifier: "IS_NULL",
    });
    fireEvent.click(screen.getByLabelText(`${label} comparison: unpopulated`));
    fireEvent.click(
      screen.getByText("populated", {
        selector: ".dropdown-menu.show .dropdown-item",
      }),
    );
    expect(select).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "Search" }));
    expect(query.mock.lastCall?.[0].input[field]).toEqual({
      modifier: "NOT_NULL",
    });
  });

  it("does not query invalid numeric URL filters and keeps them editable", async () => {
    await act(async () => {
      showSearch("?height=123e12");
    });
    expect(query).toHaveBeenLastCalledWith(expect.anything(), true);
    expect(query.mock.lastCall?.[0].input.height).toBeUndefined();
    expect(screen.getByLabelText("height")).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    fireEvent.change(screen.getByLabelText("height"), {
      target: { value: "123" },
    });
    fireEvent.click(screen.getByRole("button", { name: /^Search$/ }));
    expect(query).toHaveBeenLastCalledWith(
      expect.objectContaining({
        input: expect.objectContaining({
          height: { value: 123, modifier: "EQUALS" },
        }),
      }),
      false,
    );
  });

  it("blocks invalid numeric submissions", async () => {
    await act(async () => {
      showSearch();
    });
    fireEvent.change(screen.getByLabelText("height"), {
      target: { value: "123e12" },
    });
    const form = screen
      .getByRole("button", { name: /^Search$/ })
      .closest("form");
    if (!form) throw new Error("Search form missing");
    fireEvent.submit(form);
    expect(query.mock.lastCall?.[0].input.height).toBeUndefined();
    expect(
      screen.getByText("Enter a whole number between 0 and 2147483647."),
    ).toBeInTheDocument();
  });

  it.each([
    "birthdate",
    "deathdate",
  ])("blocks invalid %s URL filters", async (field) => {
    await act(async () => {
      showSearch(`?${field}=20081231231`);
    });
    expect(query).toHaveBeenLastCalledWith(expect.anything(), true);
    expect(query.mock.lastCall?.[0].input[field]).toBeUndefined();
    expect(
      screen.getByText("Enter a date as YYYY, YYYY-MM, or YYYY-MM-DD."),
    ).toBeInTheDocument();
    fireEvent.change(
      screen.getByLabelText(field === "birthdate" ? "Birthdate" : "Deathdate"),
      { target: { value: "2008" } },
    );
    fireEvent.click(screen.getByRole("button", { name: /^Search$/ }));
    expect(query.mock.lastCall?.[0].input[field]).toEqual({
      value: "2008",
      modifier: "EQUALS",
    });
    expect(query.mock.lastCall?.[1]).toBe(false);
  });

  it("rejects ages below 18 and accepts the boundary", async () => {
    await act(async () => {
      showSearch("?age=17");
    });
    expect(query).toHaveBeenLastCalledWith(expect.anything(), true);
    expect(screen.getByLabelText("age")).toHaveAttribute("min", "18");
    expect(screen.getByLabelText("age")).toHaveAttribute("max", "100");
    expect(
      screen.getByText("Enter a whole number between 18 and 100."),
    ).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText("age"), { target: { value: "18" } });
    fireEvent.click(screen.getByRole("button", { name: /^Search$/ }));
    expect(query.mock.lastCall?.[0].input.age).toEqual({
      value: 18,
      modifier: "EQUALS",
    });
    expect(query.mock.lastCall?.[1]).toBe(false);
  });

  it("keeps the form available after a failed query", async () => {
    query.mockReturnValue({ loading: false, error: new Error("Query failed") });
    await act(async () => {
      showSearch();
    });
    expect(screen.getByLabelText("height")).toBeInTheDocument();
    expect(screen.getByText(/Failed to load performers/)).toBeInTheDocument();
  });
});
