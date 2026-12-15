import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { largestCenteredRect } from "src/components/cropFrame";
import {
  CropGuideAxisEnum,
  CropGuideRoleEnum,
  ImageTypeEnum,
  ImageTypeGroupEnum,
  type ImageTypeGroupsQuery,
} from "src/graphql";
import { beforeEach, describe, expect, it, vi } from "vitest";

import ImageEditorModal from "../ImageEditorModal";
import { loadPreview } from "./loadPreview";

const createImage = vi.hoisted(() => vi.fn());
vi.mock("src/graphql", async (load) => ({
  ...(await load<typeof import("src/graphql")>()),
  useAddImage: () => [createImage, { loading: false }],
  useRecropImage: () => [vi.fn(), { loading: false }],
}));

type Groups = ImageTypeGroupsQuery["imageTypeGroups"];

const template = (aspectRatio: number) => ({
  __typename: "CropTemplate" as const,
  aspect_ratio: aspectRatio,
  guides: [
    {
      __typename: "CropGuide" as const,
      axis: CropGuideAxisEnum.Y,
      position: 0.425,
      role: CropGuideRoleEnum.ANCHOR,
      label: "Bisects the eyes",
    },
  ],
});

const GROUPS: Groups = [
  {
    __typename: "ImageTypeGroup" as const,
    enabled: true,
    key: ImageTypeGroupEnum.CROP,
    name: "Crop",
    description: "How much of the subject is in frame?",
    types: [
      {
        __typename: "ImageType" as const,
        enabled: true,
        key: ImageTypeEnum.CROP_FACE,
        name: "Face",
        description: "Collarbone up.",
        conflicts_with: [],
        crop_template: template(2 / 3),
      },
      {
        __typename: "ImageType" as const,
        enabled: true,
        key: ImageTypeEnum.CROP_WIDE,
        name: "Wide",
        description: "Subject horizontal.",
        conflicts_with: [],
        crop_template: template(16 / 9),
      },
      {
        __typename: "ImageType" as const,
        enabled: true,
        key: ImageTypeEnum.CROP_TORSO,
        name: "Torso",
        description: "Hips to shoulders.",
        conflicts_with: [],
        crop_template: null,
      },
    ],
  },
  {
    __typename: "ImageTypeGroup" as const,
    enabled: true,
    key: ImageTypeGroupEnum.VIEW,
    name: "Pose",
    description: "Which way is the subject facing?",
    types: [
      {
        __typename: "ImageType" as const,
        enabled: true,
        key: ImageTypeEnum.VIEW_FRONT,
        name: "Front",
        description: null,
        conflicts_with: [],
        crop_template: null,
      },
    ],
  },
];

const file = () => new File(["pixels"], "photo.jpg", { type: "image/jpeg" });

let displaySize = { width: 300, height: 300 };
beforeEach(() => {
  displaySize = { width: 300, height: 300 };
});

const uploadButton = () => screen.getByRole("button", { name: "Add photo" });
const upload = (user: ReturnType<typeof userEvent.setup>) =>
  user.click(uploadButton());
const reset = (user: ReturnType<typeof userEvent.setup>) =>
  user.click(screen.getByRole("button", { name: "Reset" }));

const setup = (groups = GROUPS) => {
  createImage
    .mockReset()
    .mockResolvedValue({ data: { imageCreate: { id: "saved" } } });
  const utils = render(
    <ImageEditorModal
      source={{ kind: "upload", file: file() }}
      allowCrop={groups.length > 0}
      groups={groups}
      onClose={vi.fn()}
      onSaved={vi.fn()}
    />,
  );
  const crops = () => screen.queryByRole("button", { name: "Reset" }) !== null;
  const dateValid = () => !(uploadButton() as HTMLButtonElement).disabled;
  return {
    ...utils,
    submitted: () => createImage.mock.lastCall?.[0].variables.imageData,
    crops,
    dateValid,
    user: userEvent.setup(),
  };
};

const ready = () => loadPreview(displaySize.width, displaySize.height);

const chooseLabel = async (
  user: ReturnType<typeof userEvent.setup>,
  name: string,
) => {
  await user.click(await screen.findByLabelText(name));
};

const frame = () => document.querySelector(".CropFrame-frame");

describe("Image upload", () => {
  it("starts at the full image and fits the frame when a template is chosen", async () => {
    const { user, crops } = setup();
    await ready();

    expect(crops()).toBe(false);
    expect(frame()).toBeNull();
    expect(screen.queryByRole("button", { name: "Resize se" })).toBeNull();

    await chooseLabel(user, "Face");

    await waitFor(() => expect(frame()).not.toBeNull());
    expect(crops()).toBe(true);
    expect(
      screen.getByRole("button", { name: "Resize se" }),
    ).toBeInTheDocument();
  });

  it("discards the frame when switching to a label without a template", async () => {
    const { user, submitted } = setup();
    await ready();
    await chooseLabel(user, "Face");
    await user.click(screen.getByRole("button", { name: "Resize se" }));
    await user.keyboard("{ArrowLeft}");
    await chooseLabel(user, "Torso");

    expect(frame()).toBeNull();
    await upload(user);
    expect(submitted().crop).toBeUndefined();
    expect(submitted().types).toEqual([ImageTypeEnum.CROP_TORSO]);
  });

  it("sends the frame and the type together", async () => {
    const { submitted, user } = setup();
    await ready();

    await chooseLabel(user, "Face");
    await upload(user);

    expect(submitted()).toEqual({
      file: expect.any(File),
      crop: largestCenteredRect(2 / 3, 1),
      types: [ImageTypeEnum.CROP_FACE],
      date: null,
    });
  });

  // Rendered separately so each measurement is free of the other's frame
  it("shapes the frame to the chosen template", async () => {
    const cropWith = async (name: string) => {
      const { submitted, user, unmount } = setup();
      await ready();
      await chooseLabel(user, name);
      await upload(user);
      unmount();
      return submitted()?.crop;
    };

    expect(await cropWith("Face")).toEqual(largestCenteredRect(2 / 3, 1));
    expect(await cropWith("Wide")).toEqual(largestCenteredRect(16 / 9, 1));
  });

  it("draws the template's guides over the frame", async () => {
    const { user } = setup();
    await ready();

    expect(document.querySelectorAll(".CropOverlay-guide")).toHaveLength(0);

    await chooseLabel(user, "Face");

    await waitFor(() =>
      expect(document.querySelectorAll(".CropOverlay-guide")).toHaveLength(1),
    );
    expect(screen.getByText("Bisects the eyes")).toBeInTheDocument();
  });

  it("offers the chosen template for download", async () => {
    const { user } = setup();
    await ready();

    expect(screen.queryByRole("link", { name: /download/i })).toBeNull();

    await chooseLabel(user, "Face");

    const link = screen.getByRole("link", { name: /download/i });
    expect(link).toHaveAttribute("href", "/crop-templates/CROP_FACE");
    expect(link).toHaveAttribute("download");
  });

  it("resets back to the untouched file", async () => {
    const { submitted, crops, user } = setup();
    await ready();

    await chooseLabel(user, "Face");
    expect(crops()).toBe(true);

    await reset(user);

    expect(crops()).toBe(false);
    expect(frame()).toBeNull();

    await upload(user);
    expect(submitted()).toEqual({
      file: expect.any(File),
      crop: undefined,
      types: [],
      date: null,
    });
  });

  it("resets a manually adjusted frame when the label switches to a different template", async () => {
    const { user } = setup();
    await ready();

    await chooseLabel(user, "Face");
    await waitFor(() => expect(frame()).not.toBeNull());

    const grip = screen.getByLabelText("Crop frame, arrow keys to move");
    grip.focus();
    const before = (frame() as HTMLElement).style.left;
    await user.keyboard("{ArrowRight}");
    const nudged = (frame() as HTMLElement).style.left;
    expect(nudged).not.toBe(before);

    await chooseLabel(user, "Wide");

    await waitFor(() => expect(frame()).not.toBeNull());
    expect((frame() as HTMLElement).style.left).not.toBe(nudged);
  });

  it("keeps the other labels through a reset", async () => {
    const { submitted, user } = setup();
    await ready();

    await chooseLabel(user, "Front");
    await chooseLabel(user, "Face");
    await reset(user);
    await upload(user);

    expect(submitted()).toEqual({
      file: expect.any(File),
      crop: undefined,
      types: [ImageTypeEnum.VIEW_FRONT],
      date: null,
    });
  });
});

describe("Image upload date validity", () => {
  it("reports the date invalid once it is out of range", async () => {
    const { user, dateValid } = setup();
    await ready();

    const dateField = await screen.findByLabelText("Image date");
    await user.type(dateField, "2099-01-01");
    dateField.blur();

    await waitFor(() => expect(dateValid()).toBe(false));
  });

  it("refuses to upload while the date is out of range", async () => {
    const { submitted, user } = setup();
    await ready();

    const dateField = await screen.findByLabelText("Image date");
    await user.type(dateField, "2099-01-01");
    dateField.blur();

    await upload(user);

    expect(submitted()).toBeUndefined();
  });
});

describe("Image upload on a picture already the right shape", () => {
  beforeEach(() => {
    displaySize = { width: 200, height: 300 };
  });

  it("labels without cropping when the frame cuts nothing", async () => {
    const { submitted, crops, user } = setup();
    await ready();

    await chooseLabel(user, "Face");

    expect(crops()).toBe(false);
    await upload(user);

    expect(submitted()).toEqual({
      file: expect.any(File),
      crop: undefined,
      types: [ImageTypeEnum.CROP_FACE],
      date: null,
    });
  });
});

describe("Image upload layout stability", () => {
  it("only shows rotation and zoom after choosing a template", async () => {
    const { user } = setup();
    await ready();

    const toolbarRows = () =>
      document.querySelectorAll(".CropFrame-toolbar").length;
    const rotateButton = () =>
      screen.queryByRole("button", { name: "Reset rotation" });

    expect(toolbarRows()).toBe(0);
    expect(rotateButton()).toBeNull();

    await chooseLabel(user, "Face");

    await waitFor(() => expect(rotateButton()).not.toBeNull());
    expect(toolbarRows()).toBe(1);
  });
});

describe("Image upload with nothing to crop to", () => {
  it("previews the file as it is and uploads it uncropped and unlabelled", async () => {
    const { submitted } = setup([]);

    await waitFor(() =>
      expect(document.querySelector(".ImageEditor-preview img")).not.toBeNull(),
    );
    expect(document.querySelector(".CropFrame")).toBeNull();
    expect(screen.queryByRole("button", { name: "Zoom in" })).toBeNull();
    expect(screen.queryByRole("radio")).toBeNull();

    await upload(userEvent.setup());

    expect(submitted()).toEqual({
      file: expect.any(File),
      crop: undefined,
      types: [],
      date: null,
    });
  });
});
