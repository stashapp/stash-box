import { useQuery } from "@apollo/client/react";
import { faTags } from "@fortawesome/free-solid-svg-icons";
import { chunk } from "lodash-es";
import { type FC, useRef, useState } from "react";
import { Button, Dropdown } from "react-bootstrap";
import { Icon, TagLink } from "src/components/fragments";
import { FindTagsDocument } from "src/graphql";
import {
  TAG_FILTER_MODE_LABELS,
  TAG_FILTER_MODES,
  type TagFilterMode,
} from "./criterion";
import TagFilter, { type TagFilterRef } from "./TagFilter";

// findTags accepts at most 100 IDs and returns results in request order.
const TAG_BATCH_SIZE = 100;

interface TagChipsProps {
  ids: string[];
  onRemove: (id: string) => void;
}

const TagChips: FC<TagChipsProps> = ({ ids, onRemove }) => {
  const { data, loading } = useQuery(FindTagsDocument, { variables: { ids } });

  return ids.map((id, index) => {
    const tag = data?.findTags[index];
    return (
      <TagLink
        key={id}
        title={tag?.name ?? (loading ? "..." : id)}
        description={tag?.description}
        onRemove={() => onRemove(id)}
      />
    );
  });
};

interface Props {
  tags: string[];
  mode: TagFilterMode;
  onChange: (tags: string[], mode: TagFilterMode) => void;
}

const TagSummary: FC<Pick<Props, "tags" | "mode">> = ({ tags, mode }) => {
  const { data } = useQuery(FindTagsDocument, {
    variables: { ids: tags },
    skip: tags.length !== 1,
  });

  if (!tags.length) return <>Filter by tags</>;
  if (tags.length === 1) {
    return (
      <>
        {mode === "exclude" ? "Excludes" : "Has"}{" "}
        {data?.findTags[0]?.name ?? "1 tag"}
      </>
    );
  }
  return (
    <>
      {TAG_FILTER_MODE_LABELS[mode]} {tags.length} tags
    </>
  );
};

const TagCriterionFilter: FC<Props> = ({ tags, mode, onChange }) => {
  const searchRef = useRef<TagFilterRef>(null);
  const [open, setOpen] = useState(false);
  // A mode chosen before the first tag only applies to this open menu.
  const [pendingMode, setPendingMode] = useState<TagFilterMode>("all");
  const selectedMode = tags.length ? mode : pendingMode;

  const changeTags = (next: string[]) => {
    if (next.length < tags.length) searchRef.current?.focus();
    setPendingMode("all");
    onChange(next, next.length ? selectedMode : "all");
  };

  return (
    <Dropdown
      className="TagCriterionFilter me-2"
      show={open}
      onBlur={({ currentTarget, relatedTarget }) => {
        if (relatedTarget && !currentTarget.contains(relatedTarget)) {
          setOpen(false);
        }
      }}
      onToggle={(show) => {
        setOpen(show);
        setPendingMode("all");
      }}
      autoClose="outside"
    >
      <Dropdown.Toggle
        as="button"
        type="button"
        className="form-select d-flex align-items-center gap-2"
      >
        <Icon icon={faTags} />
        <span className="text-truncate">
          <TagSummary tags={tags} mode={mode} />
        </span>
      </Dropdown.Toggle>
      <Dropdown.Menu className="p-3 shadow">
        <div
          className="TagCriterionFilter-modes mb-2"
          role="group"
          aria-label="Match tags"
        >
          {TAG_FILTER_MODES.map((m) => (
            <Button
              key={m}
              size="sm"
              variant={m === selectedMode ? "primary" : "secondary"}
              aria-pressed={m === selectedMode}
              onClick={() =>
                tags.length ? onChange(tags, m) : setPendingMode(m)
              }
            >
              {TAG_FILTER_MODE_LABELS[m]}
            </Button>
          ))}
        </div>
        {open && tags.length > 0 && (
          <>
            <div className="d-flex align-items-center justify-content-between">
              <span className="small">{tags.length} selected</span>
              <Button size="sm" variant="link" onClick={() => changeTags([])}>
                Clear all
              </Button>
            </div>
            <div className="TagCriterionFilter-selected mb-2">
              {chunk(tags, TAG_BATCH_SIZE).map((ids) => (
                <TagChips
                  key={ids[0]}
                  ids={ids}
                  onRemove={(id) => changeTags(tags.filter((t) => t !== id))}
                />
              ))}
            </div>
          </>
        )}
        {open && (
          <TagFilter
            selectRef={searchRef}
            tag=""
            inline
            menuPlacement="bottom"
            excludeTags={tags}
            onChange={(tag) => tag && changeTags([...tags, tag.id])}
            placeholder="Search tags"
          />
        )}
      </Dropdown.Menu>
    </Dropdown>
  );
};

export default TagCriterionFilter;
