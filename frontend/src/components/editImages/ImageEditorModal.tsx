import {
  type KeyboardEvent,
  memo,
  useCallback,
  useEffect,
  useMemo,
  useState,
} from "react";
import { Button, Form, Modal } from "react-bootstrap";
import {
  type CropRect,
  FULL_FRAME,
  isIdentity,
  largestCenteredRect,
  rotatedSize,
} from "src/components/cropFrame";
import { ErrorMessage, LoadingIndicator } from "src/components/fragments";
import ImageCategorizationFields from "src/components/image/ImageCategorizationFields";
import { ImageTypeOptions } from "src/components/image/ImageClassification";
import type { ImageCategorization } from "src/components/image/types";
import {
  type CroppableImageFragment,
  ImageTypeGroupEnum,
  useAddImage,
  useRecropImage,
} from "src/graphql";
import { errorMessage, maxImageDate, partialDateError } from "src/utils";
import CropEditor from "./CropEditor";
import {
  claimedCropType,
  type ImageSource,
  type ImageTypeGroup,
} from "./types";

interface Props {
  source: ImageSource;
  groups: ImageTypeGroup[];
  loading?: boolean;
  loadError?: string;
  allowCrop: boolean;
  onClose: () => void;
  onCopy?: Props["onSaved"];
  onSaved: (
    image: CroppableImageFragment,
    requested: ImageCategorization,
  ) => void;
}

const TemplateOptions = memo(ImageTypeOptions);
const LabelFields = memo(ImageCategorizationFields);

function centered(
  size: { width: number; height: number },
  ratio: number,
  angle = 0,
) {
  const turned = rotatedSize(size.width, size.height, angle);
  return largestCenteredRect(ratio, turned.width / turned.height, angle);
}

// The first and last controls can change when saving or when a crop is reset.
function keepTabInDialog(event: KeyboardEvent<HTMLElement>) {
  if (event.key !== "Tab") return;
  const controls = event.currentTarget.querySelectorAll<HTMLElement>(
    "button:enabled, input:enabled, a[href]",
  );
  const first = controls[0];
  const last = controls[controls.length - 1];
  if (first && event.target === (event.shiftKey ? first : last)) {
    event.preventDefault();
    (event.shiftKey ? last : first).focus();
  }
}

export default function ImageEditorModal({
  source: { file, image },
  groups,
  loading,
  loadError,
  allowCrop,
  onClose,
  onSaved,
  onCopy,
}: Props) {
  const [createImage, create] = useAddImage();
  const [recropImage, recrop] = useRecropImage();
  const saving = create.loading || recrop.loading;
  const [error, setError] = useState<string>();
  const [expanded, setExpanded] = useState(false);
  const [frame, setFrame] = useState<CropRect>();
  const [draft, setDraft] = useState<ImageCategorization>(() => ({
    types: image?.types ?? [],
    date: image?.date ?? null,
  }));

  const [fileUrl, setFileUrl] = useState<string>();
  useEffect(() => {
    if (!file) return;
    const url = URL.createObjectURL(file);
    setFileUrl(url);
    return () => URL.revokeObjectURL(url);
  }, [file]);

  // Measure the displayed original for both entry points. Older rows can have
  // pre-EXIF dimensions, and the default image URL can serve a thumbnail.
  const original = image?.originalImage ?? image;
  const src = original ? `${original.url}?size=full` : fileUrl;
  const [size, setSize] = useState<{ width: number; height: number }>();
  const [previewFailed, setPreviewFailed] = useState(false);
  const croppable =
    allowCrop &&
    file?.type !== "image/svg+xml" &&
    !file?.name.toLowerCase().endsWith(".svg");
  const cropGroup = croppable
    ? groups.find((group) => group.key === ImageTypeGroupEnum.CROP)
    : undefined;
  const visibleGroups = useMemo(
    () => groups.filter((group) => group !== cropGroup),
    [groups, cropGroup],
  );
  const selected = useMemo(
    () => claimedCropType(cropGroup, draft.types),
    [cropGroup, draft.types],
  );
  const aspectRatio = selected?.crop_template.aspect_ratio;
  const rect =
    size && aspectRatio ? (frame ?? centered(size, aspectRatio)) : FULL_FRAME;
  const cropped = !!size && !isIdentity(rect);

  const changeLabels = useCallback(
    (labels: ImageCategorization) => {
      const nextRatio = claimedCropType(cropGroup, labels.types)?.crop_template
        .aspect_ratio;
      if (nextRatio !== aspectRatio) {
        setFrame((current) =>
          size && nextRatio
            ? centered(size, nextRatio, current?.angle)
            : undefined,
        );
      }
      setDraft(labels);
    },
    [cropGroup, aspectRatio, size],
  );
  const reset = () => {
    setExpanded(false);
    setFrame(undefined);
    setDraft({
      ...draft,
      types: draft.types.filter((key) => key !== selected?.key),
    });
  };
  const canSave =
    !loading &&
    !loadError &&
    !saving &&
    !image?.organized &&
    !partialDateError(draft.date, maxImageDate()) &&
    (image ? cropped : !selected || !!size || previewFailed);

  const save = async (onSuccess = onSaved) => {
    if (!canSave) return;
    setError(undefined);
    const labels = { types: draft.types, date: draft.date ?? null };
    try {
      let saved: CroppableImageFragment | null | undefined;
      if (image) {
        const result = await recropImage({
          variables: {
            imageData: { image_id: image.id, crop: rect, ...labels },
          },
        });
        saved = result.data?.imageRecrop;
      } else {
        const result = await createImage({
          variables: {
            imageData: { file, crop: cropped ? rect : undefined, ...labels },
          },
        });
        saved = result.data?.imageCreate;
      }
      if (saved) onSuccess(saved, labels);
      else setError("Saving did not return an image.");
    } catch (cause) {
      setError(errorMessage(cause));
    }
  };

  const close = () => {
    if (saving) return;
    if (expanded) setExpanded(false);
    else onClose();
  };
  const title = image ? "Crop photo" : "Add photo";
  const saveLabel = image ? "Replace photo" : "Add photo";

  return (
    <Modal
      show
      size="xl"
      contentClassName="h-100"
      fullscreen={expanded || "md-down"}
      scrollable
      aria-labelledby="image-editor-title"
      onHide={close}
      onKeyDown={keepTabInDialog}
    >
      <Modal.Header closeButton={!saving}>
        <Modal.Title id="image-editor-title">{title}</Modal.Title>
      </Modal.Header>
      <Form
        className="ImageEditor-form"
        onSubmit={(event) => {
          event.preventDefault();
          event.stopPropagation();
          void save();
        }}
      >
        <Modal.Body>
          {loadError ? (
            <ErrorMessage error={loadError} />
          ) : loading ? (
            <LoadingIndicator message="Loading image types..." />
          ) : (
            <fieldset disabled={saving} className="ImageEditor">
              <div className="ImageEditor-image">
                {cropGroup && !expanded && (
                  <div className="mb-2">
                    <TemplateOptions
                      group={cropGroup}
                      groups={groups}
                      label="Crop template"
                      noneLabel="No crop"
                      value={draft}
                      onChange={changeLabels}
                    />
                  </div>
                )}
                {cropGroup && size && (
                  <p className="mb-1">
                    {selected
                      ? "Drag a corner to crop the photo."
                      : "Choose a template to crop the photo."}
                  </p>
                )}
                {selected && size && src ? (
                  <CropEditor
                    src={src}
                    size={size}
                    selected={selected}
                    types={draft.types}
                    value={rect}
                    onChange={setFrame}
                    expanded={expanded}
                    onToggleExpand={() => setExpanded(!expanded)}
                  />
                ) : previewFailed ? (
                  <p>
                    {file
                      ? "This file cannot be cropped. Upload it as it is."
                      : "Could not load the original image."}
                  </p>
                ) : (
                  src && (
                    <div className="ImageEditor-preview">
                      <img
                        src={src}
                        alt=""
                        onLoad={({ currentTarget }) =>
                          setSize({
                            width: currentTarget.naturalWidth,
                            height: currentTarget.naturalHeight,
                          })
                        }
                        onError={() => setPreviewFailed(true)}
                      />
                    </div>
                  )
                )}
              </div>
              {!expanded && groups.length > 0 && (
                <div className="ImageEditor-panels">
                  <LabelFields
                    visibleGroups={visibleGroups}
                    groups={groups}
                    value={draft}
                    onChange={changeLabels}
                  />
                </div>
              )}
            </fieldset>
          )}
          {error && (
            <div role="alert" className="text-danger">
              {error}
            </div>
          )}
        </Modal.Body>
        <Modal.Footer>
          {image?.organized && (
            <small className="me-auto">
              This photo is organized and cannot be cropped.
            </small>
          )}
          <Button variant="secondary" onClick={onClose} disabled={saving}>
            Cancel
          </Button>
          {cropped && (
            <Button variant="secondary" onClick={reset} disabled={saving}>
              Reset
            </Button>
          )}
          {image && onCopy && (
            <Button
              type="button"
              variant="secondary"
              disabled={!canSave}
              onClick={() => void save(onCopy)}
            >
              Add as new photo
            </Button>
          )}
          <Button type="submit" disabled={!canSave}>
            {saving ? "Saving..." : saveLabel}
          </Button>
        </Modal.Footer>
      </Form>
    </Modal>
  );
}
