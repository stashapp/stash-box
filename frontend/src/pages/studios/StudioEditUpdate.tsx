import { type FC, useState } from "react";
import { useNavigate } from "react-router-dom";

import {
  type EditUpdateQuery,
  type StudioEditDetailsInput,
  useStudioEditUpdate,
} from "src/graphql";
import { createHref, isStudio, isStudioEdit } from "src/utils";
import StudioForm from "./studioForm";
import { mergeStudioEditAliases } from "./studioForm/aliases";

type EditUpdate = NonNullable<EditUpdateQuery["findEdit"]>;

import Title from "src/components/title";
import { ROUTE_EDIT } from "src/constants";

export const StudioEditUpdate: FC<{ edit: EditUpdate }> = ({ edit }) => {
  const navigate = useNavigate();
  const [submissionError, setSubmissionError] = useState("");
  const [updateStudioEdit, { loading: saving }] = useStudioEditUpdate({
    onCompleted: (result) => {
      if (submissionError) setSubmissionError("");
      if (result.studioEditUpdate.id)
        navigate(createHref(ROUTE_EDIT, result.studioEditUpdate));
    },
    onError: (error) => setSubmissionError(error.message),
  });

  if (
    !isStudioEdit(edit.details) ||
    (edit.target !== null && !isStudio(edit.target))
  )
    return null;

  const doUpdate = (updateData: StudioEditDetailsInput, editNote: string) => {
    updateStudioEdit({
      variables: {
        id: edit.id,
        studioData: {
          edit: {
            id: edit.target?.id,
            operation: edit.operation,
            comment: editNote,
            merge_source_ids: edit.merge_sources.map((s) => s.id),
          },
          details: updateData,
        },
      },
    });
  };

  const studioName = edit?.target?.name ?? edit.details?.name;
  const initialAliases = mergeStudioEditAliases(
    edit.target?.aliases,
    edit.details,
  );

  return (
    <div>
      <Title page={`Update studio edit for "${studioName}"`} />
      <h3>
        Update studio edit for
        <i className="ms-2">
          <b>{studioName}</b>
        </i>
      </h3>
      <hr />
      <StudioForm
        studio={edit.target}
        initial={{ ...edit.details, aliases: initialAliases }}
        callback={doUpdate}
        saving={saving}
      />
      {submissionError && (
        <div className="text-danger text-end col-9">
          Error: {submissionError}
        </div>
      )}
    </div>
  );
};
