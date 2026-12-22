import {
  faSortAmountDown,
  faSortAmountUp,
} from "@fortawesome/free-solid-svg-icons";
import type { FC } from "react";
import { Button, Col, Form, InputGroup, Row } from "react-bootstrap";
import Select from "react-select";
import { ErrorMessage, Icon } from "src/components/fragments";
import SceneCard from "src/components/sceneCard";
import {
  buildTagCriterion,
  parseTagFilterMode,
  TagCriterionFilter,
} from "src/components/tagFilter";
import {
  FavoriteFilter,
  type SceneQueryInput,
  SceneSortEnum,
  SortDirectionEnum,
  useSceneCount,
  useScenes,
} from "src/graphql";
import { usePagination, useQueryParams } from "src/hooks";
import { ensureEnum } from "src/utils";
import List from "./List";

const PER_PAGE = 20;

interface Props {
  perPage?: number;
  filter?: Partial<SceneQueryInput>;
  favoriteFilter?: "performer" | "studio" | "all";
  tagsFilter?: SceneQueryInput["tags"];
}

const sortOptions = [
  { value: SceneSortEnum.DATE, label: "Release Date" },
  { value: SceneSortEnum.TITLE, label: "Title" },
  { value: SceneSortEnum.TRENDING, label: "Trending" },
  { value: SceneSortEnum.POPULARITY, label: "Popularity" },
  { value: SceneSortEnum.CREATED_AT, label: "Created At" },
  { value: SceneSortEnum.UPDATED_AT, label: "Updated At" },
  { value: SceneSortEnum.DURATION, label: "Duration" },
];

const favoriteOptions = [
  {
    label: "All Favorites",
    value: FavoriteFilter.ALL,
  },
  {
    label: "Favorite Performers",
    value: FavoriteFilter.PERFORMER,
  },
  {
    label: "Favorite Studios",
    value: FavoriteFilter.STUDIO,
  },
];

const SceneList: FC<Props> = ({
  perPage = PER_PAGE,
  filter,
  favoriteFilter,
  tagsFilter,
}) => {
  const [params, setParams] = useQueryParams({
    sort: { name: "sort", type: "string", default: SceneSortEnum.DATE },
    dir: { name: "dir", type: "string", default: SortDirectionEnum.DESC },
    favorite: { name: "favorite", type: "string", default: "NONE" },
    tag: { name: "tag", type: "string[]" },
    tagMode: { name: "tag_mode", type: "string" },
  });
  const sort = ensureEnum(SceneSortEnum, params.sort);
  const direction = ensureEnum(SortDirectionEnum, params.dir);
  const favorite =
    params.favorite !== "NONE" && ensureEnum(FavoriteFilter, params.favorite);

  const tagMode = parseTagFilterMode(params.tagMode);

  const { page, setPage } = usePagination();
  const input: SceneQueryInput = {
    page,
    per_page: perPage,
    sort,
    direction,
    ...filter,
    favorites: (favoriteFilter !== undefined && favorite) || undefined,
    tags: tagsFilter || buildTagCriterion(params.tag, tagMode),
  };

  const { loading, data } = useScenes({ input });

  // A page that isn't full is the last one, so the total is known from the rows.
  const scenes = data?.queryScenes.scenes;
  const derivedCount =
    scenes && scenes.length > 0 && scenes.length < perPage
      ? (page - 1) * perPage + scenes.length
      : undefined;

  // Pinned to page 1 so the cache key is the filter alone and paging within a
  // filter reuses the count rather than recounting.
  const { data: countData } = useSceneCount(
    { input: { ...input, page: 1 } },
    loading || derivedCount !== undefined,
  );
  const count = derivedCount ?? countData?.queryScenes.count;

  if (!loading && !data) return <ErrorMessage error="Failed to load scenes." />;

  const filters = (
    <>
      {!tagsFilter && (
        <TagCriterionFilter
          tags={params.tag}
          mode={tagMode}
          onTagsChange={(tags) => {
            const keepMode = params.tag.length > 0 && tags.length > 0;
            setParams("tag", tags, keepMode ? [] : ["tagMode"]);
          }}
          onModeChange={(mode) =>
            setParams("tagMode", mode === "all" ? undefined : mode)
          }
        />
      )}
      <InputGroup className="scene-sort w-auto">
        <Form.Select
          className="w-auto"
          onChange={(e) =>
            setParams("sort", e.currentTarget.value.toLowerCase())
          }
          defaultValue={sort ?? "name"}
        >
          {sortOptions.map((s) => (
            <option value={s.value} key={s.value}>
              {s.label}
            </option>
          ))}
        </Form.Select>
        <Button
          variant="secondary"
          onClick={() =>
            setParams(
              "dir",
              direction === SortDirectionEnum.DESC
                ? SortDirectionEnum.ASC
                : SortDirectionEnum.DESC,
            )
          }
        >
          <Icon
            icon={
              direction === SortDirectionEnum.DESC
                ? faSortAmountDown
                : faSortAmountUp
            }
          />
        </Button>
      </InputGroup>
      {favoriteFilter === "performer" || favoriteFilter === "studio" ? (
        <Form.Group controlId="favorite" className="ms-3">
          <Form.Check
            className="mt-2"
            type="switch"
            label={`Only favorite ${favoriteFilter}s`}
            defaultChecked={!!favorite}
            onChange={(e) =>
              setParams(
                "favorite",
                e.currentTarget.checked ? favoriteFilter.toUpperCase() : "NONE",
              )
            }
          />
        </Form.Group>
      ) : favoriteFilter === "all" ? (
        <Select
          className="FavoriteFilter ms-4"
          classNamePrefix="react-select"
          onChange={(val) => setParams("favorite", val ? val.value : "NONE")}
          placeholder="Favorite filter"
          isClearable
          defaultValue={
            favorite
              ? favoriteOptions.find((fav) => fav.value === favorite)
              : undefined
          }
          options={favoriteOptions}
        />
      ) : null}
    </>
  );

  const sceneCards = (scenes ?? []).map((scene) => (
    <Col xs={3} key={scene.id}>
      <SceneCard scene={scene} />
    </Col>
  ));

  return (
    <List
      page={page}
      setPage={setPage}
      perPage={perPage}
      listCount={count}
      loading={loading}
      filters={filters}
      entityName="scenes"
    >
      <Row>{sceneCards}</Row>
    </List>
  );
};

export default SceneList;
