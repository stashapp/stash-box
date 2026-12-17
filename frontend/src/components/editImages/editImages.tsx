import type { Lens } from "@hookform/lenses";
import { type FC, useState } from "react";
import { Button, Col, Row } from "react-bootstrap";
import { useFieldArray } from "react-hook-form";
import { Image as ImageInput } from "src/components/form";
import type { LightboxProps } from "src/components/image";
import type { ImageCategorization } from "src/components/image/types";
import {
  type CroppableImageFragment as Image,
  ImageTypeGroupEnum,
  type ImageTypeScopeEnum,
  useImageTypeGroups,
} from "src/graphql";
import { errorMessage } from "src/utils";
import ImageEditorModal from "./ImageEditorModal";
import ImageFileInput from "./ImageFileInput";
import type { ImageSource } from "./types";

const CLASSNAME = "EditImages";
const CLASSNAME_IMAGES = `${CLASSNAME}-images`;
const CLASSNAME_INPUT = `${CLASSNAME}-input`;

interface EditImagesProps {
  lens: Lens<Image[]>;
  maxImages?: number;
  /** Whether to allow svg/png image input */
  allowLossless?: boolean;
  original?: Image[] | undefined;
  showCategorization?: boolean;
  target?: ImageTypeScopeEnum;
}

const EditImages: FC<EditImagesProps> = ({
  lens,
  maxImages,
  allowLossless = false,
  original,
  showCategorization = false,
  target,
}) => {
  const interop = lens.interop();
  const {
    fields: images,
    append,
    remove,
    replace,
    update,
  } = useFieldArray({
    control: interop.control,
    name: interop.name,
    keyName: "key",
  });

  const [source, setSource] = useState<ImageSource>();
  const [notice, setNotice] = useState("");
  const roomForAnother = maxImages === undefined || images.length < maxImages;
  const { data, loading, error } = useImageTypeGroups(
    { target, includeDisabled: true },
    target === undefined,
  );
  const groups = data?.imageTypeGroups ?? [];
  const canCrop =
    !!target &&
    groups.some(
      (group) =>
        group.key === ImageTypeGroupEnum.CROP &&
        group.enabled &&
        group.types.some((type) => type.enabled && type.crop_template),
    );
  const openEditor = (source: ImageSource) => {
    setNotice("");
    setSource(source);
  };
  const closeEditor = () => setSource(undefined);
  const saveImage = (
    image: Image,
    requested: ImageCategorization,
    addCopy = false,
  ) => {
    if (!source) return;
    const alreadyPresent = images.some((entry) => entry.id === image.id);
    if (source.kind === "upload" || addCopy) {
      if (alreadyPresent) setNotice("This photo is already in the gallery.");
      else if (roomForAnother) append(image);
    } else if (source.image.id !== image.id) {
      const index = images.findIndex((entry) => entry.id === source.image.id);
      if (index >= 0) {
        if (alreadyPresent) remove(index);
        else update(index, image);
      }
    }
    const labelsDiffer =
      image.types.length !== requested.types.length ||
      image.types.some((type) => !requested.types.includes(type));
    if (
      target &&
      (labelsDiffer || (image.date ?? null) !== (requested.date ?? null))
    ) {
      setNotice(
        "An identical photo already exists. Its labels and date were kept.",
      );
    }
    closeEditor();
  };
  const getEditAction: LightboxProps["getEditAction"] = (image, saved) => {
    const original = image.originalImage ?? image;
    const organized = saved?.organized ?? image.organized;
    if (!canCrop || original.width <= 0 || original.height <= 0 || organized)
      return;
    return () => {
      const entry = images.find((item) => item.id === image.id);
      if (entry)
        openEditor({
          kind: "crop",
          image: { ...entry, ...saved },
        });
    };
  };
  return (
    <Row className={`${CLASSNAME} w-100`}>
      <Col xs={12} md={7} className={CLASSNAME_IMAGES}>
        {images.map((i, index) => (
          <ImageInput
            key={i.id}
            image={i}
            lightboxImages={images}
            onRemove={() => remove(index)}
            lightboxProps={{ showCategorization, getEditAction }}
          />
        ))}
      </Col>
      <Col xs={12} md={5} className={CLASSNAME_INPUT}>
        {roomForAnother && (
          <ImageFileInput
            allowLossless={allowLossless}
            onSelect={(file) => openEditor({ kind: "upload", file })}
          />
        )}
        {notice && (
          <p className="mt-2" role="status">
            {notice}
          </p>
        )}
        {source && (
          <ImageEditorModal
            source={source}
            groups={groups}
            loading={loading && !data}
            loadError={error && errorMessage(error)}
            allowCrop={canCrop}
            onClose={closeEditor}
            onSaved={saveImage}
            onCopy={
              roomForAnother
                ? (image, labels) => saveImage(image, labels, true)
                : undefined
            }
          />
        )}
        <div className="mt-4 d-flex">
          <Button
            variant="danger"
            onClick={() => {
              if (original) replace(original);
              setNotice("");
            }}
            disabled={original === undefined}
            className="ms-auto mt-auto"
          >
            Reset Images
          </Button>
        </div>
      </Col>
    </Row>
  );
};

export default EditImages;
