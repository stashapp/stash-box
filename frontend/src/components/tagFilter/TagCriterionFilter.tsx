import { useQuery } from "@apollo/client/react";
import { chunk } from "lodash-es";
import type { FC } from "react";
import { Form } from "react-bootstrap";
import { TagLink } from "src/components/fragments";
import { FindTagsDocument } from "src/graphql";
import {
  parseTagFilterMode,
  TAG_FILTER_MODE_LABELS,
  TAG_FILTER_MODES,
  type TagFilterMode,
} from "./criterion";
import TagFilter from "./TagFilter";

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
  onTagsChange: (tags: string[]) => void;
  onModeChange: (mode: TagFilterMode) => void;
}

const TagCriterionFilter: FC<Props> = ({
  tags,
  mode,
  onTagsChange,
  onModeChange,
}) => (
  <div className="TagCriterionFilter d-flex align-items-center flex-wrap">
    {tags.length > 0 && (
      <Form.Select
        className="w-auto me-2"
        aria-label="Tag filter mode"
        value={mode}
        onChange={(e) =>
          onModeChange(parseTagFilterMode(e.currentTarget.value))
        }
      >
        {TAG_FILTER_MODES.map((m) => (
          <option value={m} key={m}>
            {TAG_FILTER_MODE_LABELS[m]}
          </option>
        ))}
      </Form.Select>
    )}
    {chunk(tags, TAG_BATCH_SIZE).map((ids) => (
      <TagChips
        key={ids[0]}
        ids={ids}
        onRemove={(id) => onTagsChange(tags.filter((t) => t !== id))}
      />
    ))}
    <TagFilter
      tag=""
      excludeTags={tags}
      onChange={(t) => t && onTagsChange([...tags, t.id])}
      placeholder={tags.length > 0 ? "Add tag" : "Filter by tag"}
    />
  </div>
);

export default TagCriterionFilter;
