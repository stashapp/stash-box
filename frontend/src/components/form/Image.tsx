import { faRecycle, faXmark } from "@fortawesome/free-solid-svg-icons";
import type { FC } from "react";
import { Button } from "react-bootstrap";

import {
  CropSizeWarning,
  judgedCropSizeVerdict,
} from "src/components/cropFrame";
import { Icon } from "src/components/fragments";
import Image, { type LightboxProps } from "src/components/image";
import ImageOrganizedIndicator from "src/components/image/ImageOrganizedIndicator";
import type { CroppableImageFragment } from "src/graphql";
import { useImageCategorizationFragment } from "src/hooks";

interface ImageProps {
  image: CroppableImageFragment;
  lightboxImages?: CroppableImageFragment[];
  onRemove: () => void;
  lightboxProps?: LightboxProps;
}

const CLASSNAME = "ImageInput";
const CLASSNAME_IMAGE = `${CLASSNAME}-image`;
const CLASSNAME_REMOVE = `${CLASSNAME}-remove`;

const ImageInput: FC<ImageProps> = ({
  image,
  lightboxImages,
  onRemove,
  lightboxProps,
}) => {
  const saved = useImageCategorizationFragment(image.id);
  const recrop = lightboxProps?.getEditAction?.(image, saved);
  return (
    <div className={CLASSNAME}>
      <div className="ImageInput-thumbnail">
        <Button
          variant="danger"
          className={CLASSNAME_REMOVE}
          onClick={() => onRemove()}
        >
          <Icon icon={faXmark} />
        </Button>
        {recrop && (
          <Button
            type="button"
            variant="secondary"
            className="ImageInput-recrop"
            aria-label="Recrop image"
            title="Recrop image"
            onClick={recrop}
          >
            <Icon icon={faRecycle} />
          </Button>
        )}
        <Image
          images={image}
          className={CLASSNAME_IMAGE}
          lightboxImages={lightboxImages}
          lightboxProps={lightboxProps}
          size={300}
        />
        {lightboxProps?.showCategorization && (
          <ImageOrganizedIndicator
            imageId={image.id}
            organized={image.organized}
          />
        )}
      </div>
      <div className="text-center">
        {image.width} x {image.height}
      </div>
      <CropSizeWarning
        verdict={judgedCropSizeVerdict(
          image,
          image.originalImage ?? undefined,
          saved?.types ?? image.types,
        )}
      />
    </div>
  );
};

export default ImageInput;
