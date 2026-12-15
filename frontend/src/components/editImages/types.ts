import type { CroppableImageFragment, ImageTypeGroupsQuery } from "src/graphql";

export type ImageTypeGroup = ImageTypeGroupsQuery["imageTypeGroups"][number];

type ImageType = ImageTypeGroup["types"][number];
export type CropType = ImageType & {
  crop_template: NonNullable<ImageType["crop_template"]>;
};

export const claimedCropType = (
  group: ImageTypeGroup | undefined,
  types: readonly string[],
) =>
  group?.types.find(
    (t): t is CropType => !!t.crop_template && types.includes(t.key),
  );

export type ImageSource =
  | { kind: "upload"; file: File; image?: never }
  | { kind: "crop"; file?: never; image: CroppableImageFragment };
