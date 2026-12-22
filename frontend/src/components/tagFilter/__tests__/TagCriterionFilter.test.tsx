import { fireEvent, screen } from "@testing-library/react";
import { chunk } from "lodash-es";
import { useLocation } from "react-router-dom";
import SceneList from "src/components/list/SceneList";
import { CriterionModifier, FindTagsDocument, useScenes } from "src/graphql";
import SearchTagsGQL from "src/graphql/queries/SearchTags.gql";
import { renderForm } from "src/test/renderForm";
import { describe, expect, it, vi } from "vitest";
import TagCriterionFilter from "../TagCriterionFilter";

vi.mock("src/graphql", async (importOriginal) => ({
  ...(await importOriginal<typeof import("src/graphql")>()),
  useScenes: vi.fn(() => ({ data: { queryScenes: { scenes: [] } } })),
  useSceneCount: () => ({ data: { queryScenes: { count: 0 } } }),
}));

const tag = (id: string) => ({
  __typename: "Tag",
  id,
  name: `tag-${id}`,
  description: null,
  aliases: [],
  deleted: false,
  category: null,
});

const findTagsMock = (ids: string[]) => ({
  request: { query: FindTagsDocument, variables: { ids } },
  result: { data: { findTags: ids.map(tag) } },
});

const searchMock = {
  request: { query: SearchTagsGQL, variables: { term: "new", limit: 25 } },
  result: { data: { exact: tag("new"), query: [tag("a"), tag("new")] } },
};

const button = (name: string) => screen.getByRole("button", { name });
const search = async () => {
  fireEvent.change(screen.getByRole("combobox", { name: "Search tags" }), {
    target: { value: "new" },
  });
  return screen.findByText("tag-new", {}, { timeout: 3000 });
};

const renderFilter = (tags: string[] = []) => {
  const onChange = vi.fn();
  renderForm(
    <TagCriterionFilter tags={tags} mode="all" onChange={onChange} />,
    { mocks: [...chunk(tags, 100).map(findTagsMock), searchMock] },
  );
  return onChange;
};

describe("TagCriterionFilter", () => {
  it("keeps the toolbar to one button and focuses search when opened", () => {
    renderFilter();
    expect(screen.getAllByRole("button")).toHaveLength(1);
    expect(screen.queryByRole("combobox")).toBeNull();
    fireEvent.click(button("Filter by tags"));
    expect(screen.getByRole("combobox", { name: "Search tags" })).toHaveFocus();
    expect(button("All of")).toHaveAttribute("aria-pressed", "true");
  });

  it("closes when tabbing from search to the next toolbar control", async () => {
    const { user } = renderForm(<SceneList />);
    const toggle = button("Filter by tags");
    await user.click(toggle);
    await user.tab();
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("combobox")).toHaveFocus();
  });

  it("returns focus to search after removing or clearing tags so Escape closes the menu", async () => {
    const { user } = renderForm(<SceneList />, {
      route: "/scenes?tag=a&tag=b",
      mocks: [findTagsMock(["a", "b"]), findTagsMock(["a"])],
    });
    const toggle = button("All of 2 tags");
    await user.click(toggle);
    const input = screen.getByRole("combobox", { name: "Search tags" });
    const remove = await screen.findByRole("button", { name: "Remove tag-b" });
    await user.tab({ shift: true });
    expect(remove).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(input).toHaveFocus();
    await user.tab({ shift: true });
    await user.tab({ shift: true });
    expect(button("Clear all")).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(input).toHaveFocus();
    await user.keyboard("{Escape}");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(toggle).toHaveFocus();
  });

  it("uses each bookmarked tag once in the summary, chips and scene query", async () => {
    const { user } = renderForm(<SceneList />, {
      route: "/scenes?tag=b&tag=a&tag=b&tag_mode=exclude",
      mocks: [findTagsMock(["b", "a"])],
    });
    expect(vi.mocked(useScenes).mock.lastCall?.[0].input.tags).toEqual({
      value: ["b", "a"],
      modifier: CriterionModifier.EXCLUDES,
    });
    await user.click(button("None of 2 tags"));
    expect(
      await screen.findAllByRole("button", { name: "Remove tag-b" }),
    ).toHaveLength(1);
  });

  it("appends a search result without offering selected tags again", async () => {
    const onChange = renderFilter(["a", "b"]);
    fireEvent.click(button("All of 2 tags"));
    const result = await search();
    expect(screen.getAllByText("tag-a")).toHaveLength(1);
    fireEvent.click(result);
    expect(onChange).toHaveBeenCalledWith(["a", "b", "new"], "all");
  });

  it("loads a single bookmarked tag into the summary", async () => {
    renderFilter(["a"]);
    expect(
      await screen.findByRole("button", { name: "Has tag-a" }),
    ).toBeInTheDocument();
  });

  it("splits selections above the 100 ID lookup limit", async () => {
    renderFilter(Array.from({ length: 101 }, (_, i) => String(i)));
    fireEvent.click(button("All of 101 tags"));
    expect(await screen.findByText("tag-99")).toBeInTheDocument();
    expect(await screen.findByText("tag-100")).toBeInTheDocument();
  });

  it("changes mode and clears the selection from inside the menu", () => {
    const onChange = renderFilter(["a", "b"]);
    fireEvent.click(button("All of 2 tags"));
    fireEvent.click(button("Any of"));
    expect(onChange).toHaveBeenCalledWith(["a", "b"], "any");
    fireEvent.click(button("Clear all"));
    expect(onChange).toHaveBeenLastCalledWith([], "all");
  });
});

const Location = () => {
  const { search, hash } = useLocation();
  return (
    <output>
      {search}
      {hash}
    </output>
  );
};

it("applies a mode with the first tag and resets it on removing the last", async () => {
  renderForm(
    <>
      <SceneList favoriteFilter="all" />
      <Location />
    </>,
    {
      route: "/scenes?favorite=all&page=3#scenes",
      mocks: [searchMock, findTagsMock(["new"])],
    },
  );

  fireEvent.click(button("Filter by tags"));
  fireEvent.click(button("None of"));
  expect(screen.getByRole("status")).toHaveTextContent(
    /^\?favorite=all&page=3#scenes$/,
  );
  fireEvent.click(await search());
  expect(screen.getByRole("status")).toHaveTextContent(
    /^\?favorite=all&tag=new&tag_mode=exclude#scenes$/,
  );
  expect(vi.mocked(useScenes).mock.lastCall?.[0].input.tags).toEqual({
    value: ["new"],
    modifier: CriterionModifier.EXCLUDES,
  });
  fireEvent.click(
    await screen.findByRole("button", { name: "Remove tag-new" }),
  );
  expect(screen.getByRole("status")).toHaveTextContent(
    /^\?favorite=all#scenes$/,
  );
  expect(button("All of")).toHaveAttribute("aria-pressed", "true");
  expect(vi.mocked(useScenes).mock.lastCall?.[0].input.tags).toBeUndefined();
});
