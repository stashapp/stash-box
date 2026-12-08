import { screen, waitFor } from "@testing-library/react";
import type { ComponentProps } from "react";
import { largestCenteredRect } from "src/components/cropFrame";
import {
  type CroppableImageFragment,
  ImageTypeEnum,
  ImageTypeGroupEnum,
  type ImageTypeGroupsQuery,
  RecropImageDocument,
} from "src/graphql";
import { renderForm } from "src/test/renderForm";
import { describe, expect, it, vi } from "vitest";

import ImageEditorModal from "../ImageEditorModal";
import { loadPreview } from "./loadPreview";

type Groups = ImageTypeGroupsQuery["imageTypeGroups"];

const image = (types: ImageTypeEnum[]): CroppableImageFragment => ({
  __typename: "Image" as const,
  id: "img-1",
  url: "https://example.com/img-1.jpg",
  width: 800,
  height: 1200,
  types,
  date: null,
  organized: false,
});

const cropType = (key: ImageTypeEnum, name: string, aspectRatio: number) => ({
  __typename: "ImageType" as const,
  enabled: true,
  key,
  name,
  description: null,
  conflicts_with: [] as ImageTypeEnum[],
  crop_template: {
    __typename: "CropTemplate" as const,
    aspect_ratio: aspectRatio,
    guides: [],
  },
});

const groupsWithTemplate = (aspectRatio: number): Groups => [
  {
    __typename: "ImageTypeGroup" as const,
    enabled: true,
    key: ImageTypeGroupEnum.CROP,
    name: "Crop",
    description: null,
    types: [cropType(ImageTypeEnum.CROP_FACE, "Face", aspectRatio)],
  },
];

// What an untouched save of img-1 sends: the largest centred frame of the template's shape
const recropMock = (
  rect: ReturnType<typeof largestCenteredRect>,
  types = [ImageTypeEnum.CROP_FACE],
  date: string | null = null,
) => ({
  request: {
    query: RecropImageDocument,
    variables: {
      imageData: { image_id: "img-1", crop: rect, types, date },
    },
  },
  result: {
    data: {
      imageRecrop: {
        __typename: "Image" as const,
        id: "img-2",
        url: "https://example.com/img-2.jpg",
        width: 800,
        height: 800,
        types,
        date,
      },
    },
  },
});

type Mocks = NonNullable<
  NonNullable<Parameters<typeof renderForm>[1]>["mocks"]
>;

const setup = async (
  groups: Groups,
  props: Partial<ComponentProps<typeof ImageEditorModal>> = {},
  mocks: Mocks = [],
  displaySize = [800, 1200],
) => {
  const onRecropped = vi.fn();
  const onClose = vi.fn();
  const utils = renderForm(
    <ImageEditorModal
      source={{ kind: "crop", image: image([ImageTypeEnum.CROP_FACE]) }}
      groups={groups}
      allowCrop
      onClose={onClose}
      onSaved={onRecropped}
      {...props}
    />,
    { mocks },
  );
  const src = await loadPreview(displaySize[0], displaySize[1]);
  return { ...utils, onRecropped, onClose, src };
};

const saved = (
  onRecropped: ReturnType<typeof vi.fn>,
  mock: ReturnType<typeof recropMock>,
) =>
  waitFor(() =>
    expect(onRecropped).toHaveBeenCalledWith(mock.result.data.imageRecrop, {
      types: mock.request.variables.imageData.types,
      date: mock.request.variables.imageData.date,
    }),
  );

describe("ImageEditorModal with a saved image", () => {
  it("places the crop template choice before the canvas", async () => {
    await setup(groupsWithTemplate(1));
    const selector = screen.getByRole("group", { name: "Crop template" });
    expect(selector).toContainElement(
      screen.getByRole("radio", { name: "Face" }),
    );
    const frame = screen.getByLabelText("Crop frame, arrow keys to move");
    expect(
      selector.compareDocumentPosition(frame) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
  });

  it("frames a legacy original using its displayed dimensions", async () => {
    const original = {
      __typename: "Image" as const,
      id: "original",
      url: "/images/original",
      width: 200,
      height: 300,
    };
    const source = {
      kind: "crop" as const,
      image: { ...image([ImageTypeEnum.CROP_FACE]), originalImage: original },
    };
    const { src } = await setup(
      groupsWithTemplate(1.5),
      { source },
      [],
      [300, 200],
    );
    expect(src).toMatch(/\/images\/original\?size=full$/);
    expect(screen.getByText("300 × 200 px")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save crop" })).toBeDisabled();
  });

  it("expands the same canvas and preserves the frame on Escape", async () => {
    const { user, onClose } = await setup(groupsWithTemplate(1));
    const grip = screen.getByLabelText("Crop frame, arrow keys to move");
    await user.click(screen.getByRole("button", { name: "Expand canvas" }));
    expect(screen.getAllByRole("dialog")).toHaveLength(1);
    expect(screen.getByLabelText("Crop frame, arrow keys to move")).toBe(grip);
    await user.keyboard("{Escape}");
    await screen.findByRole("button", { name: "Expand canvas" });
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByLabelText("Crop frame, arrow keys to move")).toBe(grip);
  });

  it("disables saving while the frame is the full picture", async () => {
    await setup(groupsWithTemplate(800 / 1200));
    expect(screen.getByText(/drag a corner to crop/i)).toBeVisible();
    expect(screen.getByRole("button", { name: "Save crop" })).toBeDisabled();
  });

  it("starts from the template the image is already labelled with", async () => {
    await setup(groupsWithTemplate(1));
    expect(screen.getByRole("button", { name: "Save crop" })).toBeEnabled();
  });

  it("keeps the submitted draft in place while the server saves it", async () => {
    const mock = recropMock(largestCenteredRect(1, 800 / 1200));
    const { user, onClose } = await setup(groupsWithTemplate(1), {}, [
      { ...mock, delay: Infinity },
    ]);
    await user.click(screen.getByRole("button", { name: "Save crop" }));
    expect(screen.getByLabelText("Image date")).toBeDisabled();
    expect(screen.getByRole("button", { name: "Saving..." })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Resize se" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    await user.keyboard("{Escape}");
    expect(onClose).not.toHaveBeenCalled();
  });

  it("offers the claimed template for download, as the upload form does", async () => {
    await setup(groupsWithTemplate(1));
    const link = screen.getByRole("link", { name: /download/i });
    expect(link).toHaveAttribute("href", "/crop-templates/CROP_FACE");
    expect(link).toHaveAttribute("download");
  });

  it("sends the image's current labels and date along with the crop", async () => {
    const rect = largestCenteredRect(1, 800 / 1200);
    // MockedProvider only resolves on an exact variables match
    const mock = recropMock(rect, [ImageTypeEnum.CROP_FACE], "2021-05");
    const { user, onRecropped } = await setup(
      groupsWithTemplate(1),
      {
        source: {
          kind: "crop",
          image: { ...image([ImageTypeEnum.CROP_FACE]), date: "2021-05" },
        },
      },
      [mock],
    );

    await user.click(screen.getByRole("button", { name: "Save crop" }));

    await saved(onRecropped, mock);
  });

  describe("adding as new instead of replacing", () => {
    it("adds the crop directly from the footer", async () => {
      const mock = recropMock(largestCenteredRect(1, 800 / 1200));
      const { user, onRecropped } = await setup(
        groupsWithTemplate(1),
        { source: { kind: "copy", image: image([ImageTypeEnum.CROP_FACE]) } },
        [mock],
      );

      await user.click(screen.getByRole("button", { name: "Add copy" }));

      await saved(onRecropped, mock);
    });

    it("requires conflicting labels to be cleared before selecting the crop", async () => {
      const face = groupsWithTemplate(1)[0];
      const groups: Groups = [
        {
          ...face,
          types: [
            { ...face.types[0], conflicts_with: [ImageTypeEnum.DRESS_TOPLESS] },
            cropType(ImageTypeEnum.CROP_TORSO, "Torso", 3 / 4),
          ],
        },
        {
          __typename: "ImageTypeGroup" as const,
          enabled: true,
          key: ImageTypeGroupEnum.DRESS,
          name: "State of dress",
          description: null,
          types: [
            {
              __typename: "ImageType" as const,
              enabled: true,
              key: ImageTypeEnum.DRESS_TOPLESS,
              name: "Topless",
              description: null,
              conflicts_with: [ImageTypeEnum.CROP_FACE],
              crop_template: null,
            },
          ],
        },
      ];
      const mock = recropMock(largestCenteredRect(1, 800 / 1200));
      const { user, onRecropped } = await setup(
        groups,
        {
          source: {
            kind: "copy",
            image: image([
              ImageTypeEnum.CROP_TORSO,
              ImageTypeEnum.DRESS_TOPLESS,
            ]),
          },
        },
        [mock],
      );

      expect(screen.getByRole("radio", { name: "Face" })).toBeDisabled();
      await user.click(screen.getByRole("radio", { name: "None" }));
      await user.click(screen.getByRole("radio", { name: "Face" }));
      await user.click(screen.getByRole("button", { name: "Add copy" }));

      await saved(onRecropped, mock);
    });

    it("lets a crop added as new claim a different crop type", async () => {
      const face = groupsWithTemplate(1)[0];
      const groups: Groups = [
        {
          ...face,
          types: [
            ...face.types,
            cropType(ImageTypeEnum.CROP_TORSO, "Torso", 3 / 4),
          ],
        },
      ];
      const mock = recropMock(largestCenteredRect(3 / 4, 800 / 1200), [
        ImageTypeEnum.CROP_TORSO,
      ]);
      const { user, onRecropped } = await setup(
        groups,
        { source: { kind: "copy", image: image([ImageTypeEnum.CROP_FACE]) } },
        [mock],
      );

      expect(screen.getByRole("radio", { name: "Face" })).toBeChecked();
      await user.click(screen.getByRole("radio", { name: "Torso" }));
      await user.click(screen.getByRole("button", { name: "Add copy" }));

      await saved(onRecropped, mock);
    });

    // An organized source's framing is vouched for, so a re-crop can only be added alongside
    it("offers no choice for an organized source: the crop is always added as new", async () => {
      const mock = recropMock(largestCenteredRect(1, 800 / 1200));
      const { user, onRecropped } = await setup(
        groupsWithTemplate(1),
        {
          source: {
            kind: "copy",
            image: { ...image([ImageTypeEnum.CROP_FACE]), organized: true },
          },
        },
        [mock],
      );

      expect(
        screen.getByText(
          "This photo is organized. Your crop will be saved as a copy.",
        ),
      ).toBeInTheDocument();
      expect(
        screen.queryByRole("button", {
          name: "Save crop",
        }),
      ).not.toBeInTheDocument();

      await user.click(screen.getByRole("button", { name: "Add copy" }));

      await saved(onRecropped, mock);
    });
  });

  it("closes without saving on Cancel", async () => {
    const { user, onClose, onRecropped } = await setup(groupsWithTemplate(1));

    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onRecropped).not.toHaveBeenCalled();
  });
});
