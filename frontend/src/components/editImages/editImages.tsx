import { useApolloClient } from "@apollo/client/react";
import type { Lens } from "@hookform/lenses";
import { type FC, useState } from "react";
import { Button, Col, Dropdown, Row } from "react-bootstrap";
import { useFieldArray } from "react-hook-form";
import { Image as ImageInput } from "src/components/form";
import type { LightboxProps } from "src/components/image";
import type { ImageCategorization } from "src/components/image/types";
import {
  type CroppableImageFragment as Image,
  ImageCategorizationFragmentDoc,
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
  const client = useApolloClient();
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
  const openEditor = (source: ImageSource) => {
    setNotice("");
    setSource(source);
  };
  const closeEditor = () => setSource(undefined);
  const saveImage = (image: Image, requested: ImageCategorization) => {
    if (!source) return;
    const alreadyPresent = images.some((entry) => entry.id === image.id);
    if (source.kind !== "crop") {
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
  const copySources =
    roomForAnother && target
      ? images.filter((image) => {
          const original = image.originalImage ?? image;
          return original.width > 0 && original.height > 0;
        })
      : [];
  const openCopy = (image: Image) => {
    const saved = client.readFragment({
      id: client.cache.identify({ __typename: "Image", id: image.id }),
      fragment: ImageCategorizationFragmentDoc,
    });
    openEditor({ kind: "copy", image: { ...image, ...saved } });
  };
  const getEditAction: LightboxProps["getEditAction"] = (image, saved) => {
    const original = image.originalImage ?? image;
    const organized = saved?.organized ?? image.organized;
    if (
      !target ||
      original.width <= 0 ||
      original.height <= 0 ||
      (organized && !roomForAnother)
    )
      return;
    return () => {
      const entry = images.find((item) => item.id === image.id);
      if (entry)
        openEditor({
          kind: organized ? "copy" : "crop",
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
        {copySources.length === 1 && (
          <Button
            variant="secondary"
            className="mt-2"
            onClick={() => openCopy(copySources[0])}
          >
            Make a cropped copy
          </Button>
        )}
        {copySources.length > 1 && (
          <Dropdown className="mt-2">
            <Dropdown.Toggle variant="secondary">
              Make a cropped copy
            </Dropdown.Toggle>
            <Dropdown.Menu className="EditImages-source-menu">
              <Dropdown.Header>Choose a source photo</Dropdown.Header>
              {copySources.map((image, index) => (
                <Dropdown.Item
                  as="button"
                  type="button"
                  key={image.id}
                  onClick={() => openCopy(image)}
                >
                  <img src={`${image.url}?size=300`} alt="" loading="lazy" />
                  Photo {index + 1}
                </Dropdown.Item>
              ))}
            </Dropdown.Menu>
          </Dropdown>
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
            allowCrop={!!target}
            onClose={closeEditor}
            onSaved={saveImage}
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
