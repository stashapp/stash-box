import { screen, waitFor } from "@testing-library/react";
import {
  type EditUpdateQuery,
  OperationEnum,
  TargetTypeEnum,
} from "src/graphql";
import { configMock, sitesMock } from "src/test/graphqlMocks";
import { renderForm } from "src/test/renderForm";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { StudioEditUpdate } from "../StudioEditUpdate";

const { updateStudioEdit, useStudioEditUpdate } = vi.hoisted(() => ({
  updateStudioEdit: vi.fn(),
  useStudioEditUpdate: vi.fn(),
}));

vi.mock("src/graphql", async (importOriginal) => ({
  ...(await importOriginal<typeof import("src/graphql")>()),
  useStudioEditUpdate,
}));

vi.mock("src/components/editImages", () => ({
  default: () => <div data-testid="edit-images" />,
}));
vi.mock("src/components/editCard/ModifyEdit", async (orig) => {
  const real =
    (await orig()) as typeof import("src/components/editCard/ModifyEdit");
  return {
    ...real,
    renderStudioDetails: () => <div data-testid="render-studio-details" />,
  };
});

type EditUpdate = NonNullable<EditUpdateQuery["findEdit"]>;

const studio = {
  __typename: "Studio",
  id: "studio-1",
  name: "Studio One",
  aliases: ["alt-a", "alt-b"],
  deleted: false,
  is_favorite: false,
  parent: null,
  urls: [],
  images: [],
};

const makeEdit = ({
  target = studio,
  operation = OperationEnum.MODIFY,
  addedAliases = ["new_alias"],
  removedAliases = ["alt-b"],
}: {
  target?: typeof studio | null;
  operation?: OperationEnum;
  addedAliases?: string[];
  removedAliases?: string[];
} = {}): EditUpdate =>
  ({
    __typename: "Edit",
    id: "edit-1",
    target_type: TargetTypeEnum.STUDIO,
    operation,
    merge_sources: [],
    target,
    details: {
      __typename: "StudioEdit",
      name: "Studio One",
      added_aliases: addedAliases,
      removed_aliases: removedAliases,
      urls: [],
      parent: null,
      images: [],
    },
  }) as unknown as EditUpdate;

const aliasesContainer = () => {
  const label = screen
    .getAllByText("Aliases")
    .find((el) => el.tagName === "LABEL");
  return (label?.closest(".mb-3") ?? label?.parentElement) as HTMLElement;
};

const aliasValues = () =>
  Array.from(
    aliasesContainer().querySelectorAll(".react-select__multi-value__label"),
  ).map((el) => el.textContent);

const renderUpdate = (edit: EditUpdate) =>
  renderForm(<StudioEditUpdate edit={edit} />, {
    mocks: [configMock, sitesMock],
  });

describe("StudioEditUpdate", () => {
  beforeEach(() => {
    updateStudioEdit.mockReset();
    useStudioEditUpdate.mockReturnValue([updateStudioEdit, { loading: false }]);
  });

  it("shows pending added aliases and hides removed aliases", () => {
    renderUpdate(makeEdit());

    expect(aliasValues()).toEqual(["alt-a", "new_alias"]);
    expect(screen.queryByText("alt-b")).not.toBeInTheDocument();
  });

  it("submits the pending aliases when updating the edit", async () => {
    const { user } = renderUpdate(makeEdit());

    await user.click(screen.getByRole("tab", { name: "Confirm" }));
    const note = document.querySelector(
      'textarea[name="note"]',
    ) as HTMLTextAreaElement;
    await user.type(note, "Keep alias");
    await user.click(screen.getByRole("button", { name: "Submit Edit" }));

    await waitFor(() => expect(updateStudioEdit).toHaveBeenCalledTimes(1));
    expect(
      updateStudioEdit.mock.calls[0][0].variables.studioData.details.aliases,
    ).toEqual(["alt-a", "new_alias"]);
  });

  it("shows added aliases for create edits with no target", () => {
    renderUpdate(
      makeEdit({
        target: null,
        operation: OperationEnum.CREATE,
        removedAliases: [],
      }),
    );

    expect(aliasValues()).toEqual(["new_alias"]);
  });

  it("shows merged aliases for merge edits", () => {
    renderUpdate(
      makeEdit({
        operation: OperationEnum.MERGE,
        addedAliases: ["merged-alias"],
      }),
    );

    expect(aliasValues()).toEqual(["alt-a", "merged-alias"]);
  });
});
