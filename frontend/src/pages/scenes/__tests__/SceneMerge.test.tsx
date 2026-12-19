import { useQuery } from "@apollo/client/react";
import { screen } from "@testing-library/react";
import { FindScenesDocument, type SceneFragment } from "src/graphql";
import SearchScenesGQL from "src/graphql/queries/SearchScenes.gql";
import { configMock, sitesMock } from "src/test/graphqlMocks";
import { renderForm } from "src/test/renderForm";
import { expect, it } from "vitest";
import SceneMerge from "../SceneMerge";

const target: SceneFragment = {
  __typename: "Scene",
  id: "target",
  title: "Target",
  deleted: false,
  details: null,
  director: null,
  release_date: "2024-01-01",
  production_date: null,
  code: null,
  duration: null,
  studio: { __typename: "Studio", id: "studio", name: "Studio", parent: null },
  urls: [],
  images: [],
  performers: [],
  tags: [],
  fingerprints: [],
};
const source = {
  ...target,
  id: "source",
  title: "Source",
  director: "Director A",
};
const variables = { ids: [source.id] };

const renderMerge = async (result: SceneFragment | null) => {
  // Simulate an earlier lookup before the selected scene changed.
  const CachedMerge = () => {
    const { data } = useQuery(FindScenesDocument, { variables });
    return data ? <SceneMerge scene={target} /> : null;
  };
  const { user } = renderForm(<CachedMerge />, {
    mocks: [
      configMock,
      sitesMock,
      {
        request: { query: FindScenesDocument, variables },
        result: {
          data: { findScenes: [{ ...source, director: "Old Director" }] },
        },
      },
      {
        request: { query: FindScenesDocument, variables },
        result: { data: { findScenes: [result] } },
      },
      {
        request: {
          query: SearchScenesGQL,
          variables: { term: "Source", per_page: 25 },
        },
        result: { data: { searchScenes: { count: 1, scenes: [source] } } },
      },
    ],
  });
  const input = await screen.findByLabelText("Merge sources");
  expect(screen.queryByRole("button", { name: "Continue" })).toBeNull();
  await user.type(input, "Source");
  await user.click(await screen.findByRole("option", {}, { timeout: 3000 }));
  expect(screen.queryByPlaceholderText("Director")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Continue" }));
  return user;
};

it("refreshes a cached source and initializes the form only after Continue", async () => {
  await renderMerge(source);
  expect(await screen.findByPlaceholderText("Director")).toHaveValue(
    "Director A",
  );
  expect(screen.queryByLabelText("Merge sources")).toBeNull();
});

it.each([
  null,
  target,
  { ...source, deleted: true },
])("allows changing the selection when a source is missing, redirected or deleted (%#)", async (result) => {
  const user = await renderMerge(result);
  expect(await screen.findByRole("alert")).toHaveTextContent("already merged");
  expect(screen.queryByPlaceholderText("Director")).toBeNull();
  await user.click(screen.getByRole("button", { name: "Change selection" }));
  expect(screen.getByLabelText("Merge sources")).toBeInTheDocument();
});
