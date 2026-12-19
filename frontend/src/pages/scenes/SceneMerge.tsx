import { useQuery } from "@apollo/client/react";
import { type FC, useMemo, useState } from "react";
import { Button, Col, Row } from "react-bootstrap";
import { useNavigate } from "react-router-dom";
import { LoadingIndicator } from "src/components/fragments";
import SceneCard from "src/components/sceneCard";
import SceneSelect, {
  SceneSelectRow,
  type SceneSlim,
} from "src/components/sceneSelect";
import {
  FindScenesDocument,
  OperationEnum,
  type SceneFragment as Scene,
  type SceneEditDetailsInput,
  useSceneEdit,
} from "src/graphql";
import { editHref } from "src/utils";
import SceneForm from "./sceneForm";
import { buildSceneMerge } from "./sceneForm/merge";

interface Props {
  scene: Scene;
}

const SceneMerge: FC<Props> = ({ scene }) => {
  const navigate = useNavigate();
  const [submissionError, setSubmissionError] = useState("");
  const [mergeActive, setMergeActive] = useState(false);
  const [mergeSources, setMergeSources] = useState<SceneSlim[]>([]);

  const {
    data,
    loading: sourcesLoading,
    error: sourcesError,
  } = useQuery(FindScenesDocument, {
    variables: { ids: mergeSources.map((source) => source.id) },
    skip: !mergeActive,
    fetchPolicy: "network-only",
  });
  const loadedSources = useMemo(
    () =>
      (data?.findScenes ?? []).filter(
        (source, index): source is Scene =>
          !!source && !source.deleted && source.id === mergeSources[index]?.id,
      ),
    [data, mergeSources],
  );
  const sourcesReady =
    mergeActive &&
    !sourcesLoading &&
    !sourcesError &&
    loadedSources.length === mergeSources.length;

  const [insertSceneEdit, { loading: saving }] = useSceneEdit({
    onCompleted: (data) => {
      if (submissionError) setSubmissionError("");
      if (data.sceneEdit.id) navigate(editHref(data.sceneEdit));
    },
    onError: (error) => setSubmissionError(error.message),
  });

  const doUpdate = (insertData: SceneEditDetailsInput, editNote: string) => {
    insertSceneEdit({
      variables: {
        sceneData: {
          edit: {
            id: scene.id,
            operation: OperationEnum.MERGE,
            merge_source_ids: mergeSources.map((s) => s.id),
            comment: editNote,
          },
          details: insertData,
        },
      },
    });
  };

  const { initial, conflicts, aliasConflicts } = useMemo(
    () => buildSceneMerge(scene, loadedSources),
    [scene, loadedSources],
  );

  return (
    <div>
      <h3>
        Merge scenes into <em>{scene.title}</em>
      </h3>
      <hr />
      <Row className="g-0">
        <Col xs={6}>
          {!mergeActive && (
            <>
              <label htmlFor="scene-merge-source-select" className="form-label">
                Merge sources
              </label>
              <SceneSelect
                scenes={mergeSources}
                onChange={setMergeSources}
                message="Select scenes to merge:"
                excludeScenes={[scene.id]}
                inputId="scene-merge-source-select"
              />
              {mergeSources.length > 0 && (
                <Button
                  onClick={() => setMergeActive(true)}
                  className="ms-auto"
                >
                  Continue
                </Button>
              )}
            </>
          )}
          {mergeActive && (
            <Row className="g-3">
              <Col xs={4}>
                <h6 className="text-center">Merge Target</h6>
                <SceneCard scene={scene} />
              </Col>
              <Col xs={8}>
                <h6 className="text-center">Merge Sources</h6>
                {sourcesLoading ? (
                  <LoadingIndicator message="Loading scene details..." />
                ) : sourcesReady ? (
                  <div className="d-flex flex-column gap-3">
                    {loadedSources.map((source) => (
                      <SceneSelectRow scene={source} key={source.id} />
                    ))}
                  </div>
                ) : (
                  <div role="alert" className="text-danger">
                    {sourcesError?.message ??
                      "A selected scene is missing, deleted, or already merged."}
                    <Button
                      variant="link"
                      onClick={() => setMergeActive(false)}
                    >
                      Change selection
                    </Button>
                  </div>
                )}
              </Col>
            </Row>
          )}
        </Col>
        <Col xs={6}>
          <p>
            Applying this edit deletes the source scenes. Their IDs will resolve
            to the target scene. Fingerprint submissions and reports move to the
            target, which keeps its existing vote if a user voted on the same
            fingerprint on both scenes.
          </p>
          <p>
            Merges are hard to undo. Verify that all selected scenes are the
            same before submitting.
          </p>
        </Col>
      </Row>
      {mergeActive && sourcesReady && (
        <>
          <hr className="my-4" />
          <h5>
            Modify <em>{scene.title}</em>
          </h5>
          <Row className="g-0">
            {submissionError && (
              <div className="text-danger mb-2">Error: {submissionError}</div>
            )}
            <SceneForm
              key={loadedSources.map((source) => source.id).join(",")}
              scene={scene}
              callback={doUpdate}
              saving={saving}
              initial={initial}
              conflicts={conflicts}
              aliasConflicts={aliasConflicts}
            />
          </Row>
        </>
      )}
    </div>
  );
};

export default SceneMerge;
