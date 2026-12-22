import { fireEvent, screen } from "@testing-library/react";
import { chunk } from "lodash-es";
import { useLocation } from "react-router-dom";
import SceneList from "src/components/list/SceneList";
import { CriterionModifier, FindTagsDocument, useScenes } from "src/graphql";
import { renderForm } from "src/test/renderForm";
import { describe, expect, it, vi } from "vitest";
import TagCriterionFilter from "../TagCriterionFilter";

vi.mock("src/graphql", async (importOriginal) => ({
  ...(await importOriginal<typeof import("src/graphql")>()),
  useScenes: vi.fn(() => ({ data: { queryScenes: { scenes: [] } } })),
  useSceneCount: () => ({ data: { queryScenes: { count: 0 } } }),
}));

const findTagsMock = (ids: string[]) => ({
  request: { query: FindTagsDocument, variables: { ids } },
  result: {
    data: {
      findTags: ids.map((id) => ({
        __typename: "Tag",
        id,
        name: `tag-${id}`,
        description: null,
        aliases: [],
        deleted: false,
        category: null,
      })),
    },
  },
});

vi.mock("../TagFilter", () => ({
  default: ({
    onChange,
    excludeTags,
  }: {
    onChange: (tag: { id: string }) => void;
    excludeTags: string[];
  }) => (
    <button
      type="button"
      data-excluded={excludeTags.join(",")}
      onClick={() => onChange({ id: "new" })}
    >
      add
    </button>
  ),
}));

const renderFilter = (
  props: Partial<React.ComponentProps<typeof TagCriterionFilter>> = {},
) => {
  const onTagsChange = vi.fn();
  const onModeChange = vi.fn();
  const tags = props.tags ?? [];
  renderForm(
    <TagCriterionFilter
      tags={tags}
      mode="all"
      onTagsChange={onTagsChange}
      onModeChange={onModeChange}
      {...props}
    />,
    { mocks: chunk(tags, 100).map(findTagsMock) },
  );
  return { onTagsChange, onModeChange };
};

describe("TagCriterionFilter", () => {
  it("hides the mode selector until a tag is selected", () => {
    renderFilter();
    expect(screen.queryByLabelText("Tag filter mode")).toBeNull();
  });

  it("appends a newly picked tag and hides already selected ones", () => {
    const { onTagsChange } = renderFilter({ tags: ["a", "b"] });
    const add = screen.getByText("add");
    expect(add.dataset.excluded).toBe("a,b");
    fireEvent.click(add);
    expect(onTagsChange).toHaveBeenCalledWith(["a", "b", "new"]);
  });

  it("loads selected tags together and removes the named tag", async () => {
    const { onTagsChange } = renderFilter({ tags: ["a", "b"] });
    fireEvent.click(
      await screen.findByRole("button", { name: "Remove tag-a" }),
    );
    expect(onTagsChange).toHaveBeenCalledWith(["b"]);
  });

  it("splits selections above the 100 ID lookup limit", async () => {
    const tags = Array.from({ length: 101 }, (_, i) => String(i));
    renderFilter({ tags });
    expect(await screen.findByText("tag-99")).toBeInTheDocument();
    expect(await screen.findByText("tag-100")).toBeInTheDocument();
  });

  it("reports mode changes", () => {
    const { onModeChange } = renderFilter({ tags: ["a"] });
    fireEvent.change(screen.getByLabelText("Tag filter mode"), {
      target: { value: "exclude" },
    });
    expect(onModeChange).toHaveBeenCalledWith("exclude");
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

it("keeps exclusion until the last tag is removed and starts the next filter in all mode", async () => {
  renderForm(
    <>
      <SceneList favoriteFilter="all" />
      <Location />
    </>,
    {
      route: "/scenes?tag=a&tag=b&tag_mode=exclude&favorite=all&page=3#scenes",
      mocks: [
        findTagsMock(["a", "b"]),
        findTagsMock(["b"]),
        findTagsMock(["new"]),
      ],
    },
  );

  fireEvent.click(await screen.findByRole("button", { name: "Remove tag-a" }));
  expect(screen.getByLabelText("Tag filter mode")).toHaveValue("exclude");
  fireEvent.click(await screen.findByRole("button", { name: "Remove tag-b" }));
  expect(screen.getByRole("status")).toHaveTextContent(
    /^\?favorite=all#scenes$/,
  );
  expect(screen.queryByLabelText("Tag filter mode")).toBeNull();

  fireEvent.click(screen.getByText("add"));
  expect(screen.getByLabelText("Tag filter mode")).toHaveValue("all");
  expect(vi.mocked(useScenes).mock.lastCall?.[0].input.tags).toEqual({
    value: ["new"],
    modifier: CriterionModifier.INCLUDES_ALL,
  });
});
