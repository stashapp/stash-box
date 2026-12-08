import { useLens } from "@hookform/lenses";
import { screen, waitFor, within } from "@testing-library/react";
import type userEvent from "@testing-library/user-event";
import type { FC } from "react";
import { useForm } from "react-hook-form";
import { largestCenteredRect } from "src/components/cropFrame";
import {
  AddImageDocument,
  CropGuideAxisEnum,
  CropGuideRoleEnum,
  type CroppableImageFragment,
  ImageCategorizationDocument,
  ImageTypeEnum,
  ImageTypeGroupEnum,
  ImageTypeGroupsDocument,
  ImageTypeScopeEnum,
  RecropImageDocument,
  RoleEnum,
} from "src/graphql";
import { renderForm } from "src/test/renderForm";
import { beforeEach, describe, expect, it } from "vitest";

import EditImages from "../editImages";
import { loadPreview } from "./loadPreview";

const guides = [
  {
    __typename: "CropGuide" as const,
    axis: CropGuideAxisEnum.Y,
    position: 0.425,
    role: CropGuideRoleEnum.ANCHOR,
    label: "Bisects the eyes",
  },
  {
    __typename: "CropGuide" as const,
    axis: CropGuideAxisEnum.X,
    position: 0.5,
    role: CropGuideRoleEnum.REFERENCE,
    label: "Centre",
  },
];

const vocabularyMock = {
  request: {
    query: ImageTypeGroupsDocument,
    variables: {
      target: ImageTypeScopeEnum.PERFORMER,
      includeDisabled: true,
    },
  },
  maxUsageCount: Number.POSITIVE_INFINITY,
  result: {
    data: {
      imageTypeGroups: [
        {
          __typename: "ImageTypeGroup" as const,
          key: ImageTypeGroupEnum.CROP,
          name: "Crop",
          description: null,
          enabled: true,
          types: [
            {
              __typename: "ImageType" as const,
              key: ImageTypeEnum.CROP_FACE,
              name: "Face",
              description: null,
              enabled: true,
              conflicts_with: [],
              crop_template: {
                __typename: "CropTemplate" as const,
                aspect_ratio: 2 / 3,
                guides,
              },
            },
            {
              __typename: "ImageType" as const,
              key: ImageTypeEnum.CROP_TORSO,
              name: "Torso",
              description: null,
              enabled: true,
              conflicts_with: [],
              crop_template: null,
            },
          ],
        },
      ],
    },
  },
};

// The lightbox fetches the vocabulary without a target
const vocabularyMocks = [
  vocabularyMock,
  {
    ...vocabularyMock,
    request: {
      ...vocabularyMock.request,
      variables: { includeDisabled: true },
    },
  },
];

const image = (
  id: string,
  types: ImageTypeEnum[],
  organized = false,
): CroppableImageFragment => ({
  __typename: "Image" as const,
  id,
  url: `https://example.com/${id}.jpg`,
  width: 800,
  height: 1200,
  types,
  date: null,
  organized,
  originalImage: null,
});

const square = { ...image("a", []), width: 1000, height: 1000 };

const Harness: FC<{
  images: CroppableImageFragment[];
  original?: CroppableImageFragment[];
  maxImages?: number;
}> = ({ images, original, maxImages }) => {
  const { control } = useForm<{ images: CroppableImageFragment[] }>({
    defaultValues: { images },
  });
  const lens = useLens({ control });

  return (
    <EditImages
      lens={lens.focus("images").cast<CroppableImageFragment[]>()}
      original={original}
      target={ImageTypeScopeEnum.PERFORMER}
      maxImages={maxImages}
      showCategorization
    />
  );
};

const drawn = () => document.querySelectorAll(".CropOverlay-guide");

const open = async (user: ReturnType<typeof userEvent.setup>) => {
  const thumbnail =
    document.querySelector<HTMLButtonElement>(".ImageInput-image");
  if (!thumbnail) throw new Error("Missing gallery thumbnail");
  await user.click(thumbnail);
};

const asEditor = {
  authenticated: true,
  user: { id: "u-1", name: "editor", roles: [RoleEnum.EDIT] },
};

const categorization = (
  id: string,
  types: ImageTypeEnum[] = [],
  date: string | null = null,
) => ({
  request: { query: ImageCategorizationDocument, variables: { id } },
  maxUsageCount: Number.POSITIVE_INFINITY,
  result: {
    data: {
      findImage: {
        __typename: "Image" as const,
        id,
        types,
        date,
        organized: false,
      },
    },
  },
});

// What an untouched re-crop of the square sends; MockedProvider matches variables exactly
const recropMock = (date: string | null) => ({
  request: {
    query: RecropImageDocument,
    variables: {
      imageData: {
        image_id: "a",
        crop: largestCenteredRect(2 / 3, 1),
        types: [ImageTypeEnum.CROP_FACE],
        date,
      },
    },
  },
  result: {
    data: {
      imageRecrop: {
        ...image("b", [ImageTypeEnum.CROP_FACE]),
        width: 700,
        height: 1050,
        date,
      },
    },
  },
});

const openEditor = async (user: ReturnType<typeof userEvent.setup>) => {
  await open(user);
  await user.click(
    await screen.findByRole("button", { name: "Categorization" }),
  );
};

describe("EditImages lightbox guides", () => {
  beforeEach(() => sessionStorage.clear());

  it("draws the frame an existing image already claims", async () => {
    const { user } = renderForm(
      <Harness images={[image("a", [ImageTypeEnum.CROP_FACE])]} />,
      { mocks: [...vocabularyMocks] },
    );

    await open(user);

    const toggle = await screen.findByRole("button", { name: "Show guides" });
    expect(drawn()).toHaveLength(0);

    await user.click(toggle);

    await waitFor(() => expect(drawn()).toHaveLength(guides.length));
    expect(screen.getByText("Bisects the eyes")).toBeInTheDocument();
  });

  it("offers nothing to show for an image with no crop", async () => {
    const { user } = renderForm(<Harness images={[image("a", [])]} />, {
      mocks: [...vocabularyMocks],
    });

    await open(user);

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /guides/i })).toBeNull();
  });

  it("previews guides while the viewer's crop label is being edited", async () => {
    const { user } = renderForm(<Harness images={[image("a", [])]} />, {
      auth: asEditor,
      mocks: [...vocabularyMocks, categorization("a")],
    });
    await openEditor(user);
    await user.click(await screen.findByRole("radio", { name: "Face" }));
    await user.click(
      await screen.findByRole("button", { name: "Show guides" }),
    );
    expect(drawn()).toHaveLength(guides.length);
    await user.click(screen.getByRole("radio", { name: "None" }));
    expect(drawn()).toHaveLength(0);
  });

  // A crop the instance has no template for is a label, not a frame
  it("offers nothing to show for a crop with no template", async () => {
    const { user } = renderForm(
      <Harness images={[image("a", [ImageTypeEnum.CROP_TORSO])]} />,
      { mocks: [...vocabularyMocks] },
    );

    await open(user);

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).toBeInTheDocument(),
    );
    expect(screen.queryByRole("button", { name: /guides/i })).toBeNull();
  });
});

describe("EditImages recropping", () => {
  it("keeps the new row editable, nothing locks without a moderator sign-off", async () => {
    const { user } = renderForm(
      <Harness images={[{ ...square, types: [ImageTypeEnum.CROP_FACE] }]} />,
      {
        auth: asEditor,
        mocks: [
          ...vocabularyMocks,
          categorization("a", [ImageTypeEnum.CROP_FACE], "2021-05"),
          categorization("b", [ImageTypeEnum.CROP_FACE], "2021-05"),
          recropMock("2021-05"),
        ],
      },
    );

    await openEditor(user);
    await user.clear(await screen.findByLabelText("Image date"));
    await user.click(
      await within(
        screen.getByRole("dialog", { name: "Image viewer" }),
      ).findByRole("button", {
        name: "Crop image",
      }),
    );
    await user.click(
      await screen.findByRole("button", { name: "Keep editing" }),
    );
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Keep editing" })).toBeNull(),
    );
    expect(screen.getByLabelText("Image date")).toHaveValue("");
    await user.click(
      within(screen.getByRole("dialog", { name: "Image viewer" })).getByRole(
        "button",
        {
          name: "Crop image",
        },
      ),
    );
    await user.click(
      await screen.findByRole("button", { name: "Discard changes" }),
    );
    await loadPreview(1000, 1000);
    await user.click(
      await screen.findByRole("button", {
        name: "Save crop",
      }),
    );

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    await openEditor(user);

    expect(await screen.findByRole("radio", { name: "Face" })).toBeChecked();
    expect(screen.getByLabelText("Image date")).toHaveValue("2021-05");
    expect(screen.getByRole("button", { name: "Save" })).toBeInTheDocument();
    expect(
      within(screen.getByRole("dialog", { name: "Image viewer" })).getByRole(
        "button",
        {
          name: "Crop image",
        },
      ),
    ).toBeInTheDocument();
  });

  it("keeps the source image and appends the crop when adding as new", async () => {
    const { user } = renderForm(
      <Harness images={[{ ...square, types: [ImageTypeEnum.CROP_FACE] }]} />,
      {
        auth: asEditor,
        mocks: [
          ...vocabularyMocks,
          categorization("a", [ImageTypeEnum.CROP_FACE], "2021-05"),
          categorization("b", [ImageTypeEnum.CROP_FACE], "2021-05"),
          recropMock("2021-05"),
        ],
      },
    );

    await openEditor(user);
    await screen.findByDisplayValue("2021-05");

    await user.keyboard("{Escape}");
    await user.click(
      await screen.findByRole("button", { name: "Make a cropped copy" }),
    );
    await loadPreview(1000, 1000);
    await user.click(await screen.findByRole("button", { name: "Add copy" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );

    expect(document.querySelectorAll(".ImageInput")).toHaveLength(2);

    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it.each([
    "thumbnail",
    "viewer",
  ])("opens an unlabelled gallery image from the %s", async (entry) => {
    const { user } = renderForm(<Harness images={[square]} />, {
      mocks: vocabularyMocks,
    });
    if (entry === "viewer") {
      await open(user);
      const view = within(screen.getByRole("dialog", { name: "Image viewer" }));
      await user.click(await view.findByRole("button", { name: "Crop image" }));
    } else {
      await user.click(
        await screen.findByRole("button", { name: "Recrop image" }),
      );
      expect(screen.queryByRole("dialog", { name: "Image viewer" })).toBeNull();
    }
    await loadPreview(1000, 1000);
    expect(
      await screen.findByRole("dialog", { name: "Crop photo" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Freeform" })).toBeChecked();
    expect(screen.getByRole("button", { name: "Save crop" })).toBeDisabled();
    await user.click(await screen.findByLabelText("Face"));
    expect(screen.getByRole("button", { name: "Save crop" })).toBeEnabled();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    expect(document.querySelectorAll(".ImageInput")).toHaveLength(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it.each([
    true,
    false,
  ])("uses the existing gallery entry when a recrop is reused (add as new: %s)", async (addAsNew) => {
    const { user } = renderForm(
      <Harness
        images={[
          { ...square, types: [ImageTypeEnum.CROP_FACE] },
          image("b", []),
        ]}
      />,
      { mocks: [...vocabularyMocks, recropMock(null)] },
    );
    if (addAsNew) {
      await user.click(
        screen.getByRole("button", { name: "Make a cropped copy" }),
      );
      await user.click(screen.getByRole("button", { name: "Photo 1" }));
    } else {
      await open(user);
      await user.click(
        within(screen.getByRole("dialog", { name: "Image viewer" })).getByRole(
          "button",
          { name: "Crop image" },
        ),
      );
    }
    await loadPreview(1000, 1000);
    await user.click(
      await screen.findByRole("button", {
        name: addAsNew ? "Add copy" : "Save crop",
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    if (addAsNew)
      expect(
        screen.getByText("This photo is already in the gallery."),
      ).toHaveAttribute("role", "status");
    expect(document.querySelectorAll(".ImageInput")).toHaveLength(
      addAsNew ? 2 : 1,
    );
  });

  it("warns when identical bytes keep a different categorization", async () => {
    const mock = recropMock("2021");
    const { user } = renderForm(
      <Harness
        images={[{ ...square, types: [ImageTypeEnum.CROP_FACE], date: "2021" }]}
      />,
      {
        mocks: [
          ...vocabularyMocks,
          {
            ...mock,
            result: {
              data: { imageRecrop: image("a", [ImageTypeEnum.CROP_BUST]) },
            },
          },
        ],
      },
    );
    await user.click(
      await screen.findByRole("button", { name: "Recrop image" }),
    );
    await loadPreview(1000, 1000);
    await user.click(await screen.findByRole("button", { name: "Save crop" }));
    expect(
      await screen.findByText(/Its labels and date were kept/),
    ).toHaveAttribute("role", "status");
    expect(document.querySelectorAll(".ImageInput")).toHaveLength(1);
  });

  it("can edit a photo when the gallery is full", async () => {
    const { user } = renderForm(<Harness images={[square]} maxImages={1} />, {
      mocks: vocabularyMocks,
    });
    expect(screen.queryByLabelText("Upload photo")).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Make a cropped copy" }),
    ).toBeNull();
    await user.click(screen.getByRole("button", { name: "Recrop image" }));
    expect(
      await screen.findByRole("dialog", { name: "Crop photo" }),
    ).toBeInTheDocument();
  });

  describe("of an organized image", () => {
    const organized = {
      ...square,
      types: [ImageTypeEnum.CROP_FACE],
      organized: true,
    };

    it("re-crops only as a new image, keeping the organized one", async () => {
      const { user } = renderForm(
        <Harness images={[organized]} original={[organized]} />,
        { mocks: [...vocabularyMocks, recropMock(null)] },
      );

      await open(user);
      await user.click(
        await within(
          screen.getByRole("dialog", { name: "Image viewer" }),
        ).findByRole("button", {
          name: "Create cropped copy",
        }),
      );
      await loadPreview(1000, 1000);

      expect(
        screen.queryByRole("button", {
          name: "Save crop",
        }),
      ).not.toBeInTheDocument();
      await user.click(
        await screen.findByRole("button", {
          name: "Add copy",
        }),
      );

      await waitFor(() =>
        expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
      );
      expect(document.querySelectorAll(".ImageInput")).toHaveLength(2);
    });

    it("offers no re-crop when there is no room for another image", async () => {
      const { user } = renderForm(
        <Harness images={[organized]} original={[organized]} maxImages={1} />,
        { mocks: [...vocabularyMocks] },
      );

      await open(user);
      await screen.findByRole("button", { name: /guides/i });

      expect(
        screen.queryByRole("button", { name: "Create cropped copy" }),
      ).toBeNull();
    });
  });
});

describe("EditImages action row", () => {
  const pending = () =>
    new File(["pixels"], "photo.jpg", { type: "image/jpeg" });

  it("opens the editor in its own modal and keeps gallery actions outside it", async () => {
    const { user } = renderForm(<Harness images={[]} />, {
      mocks: [...vocabularyMocks],
    });
    await user.upload(screen.getByLabelText("Upload photo"), pending());

    await screen.findByLabelText("Face");

    const row = screen.getByRole("button", { name: "Cancel" }).parentElement;
    expect(row?.closest(".modal-footer")).not.toBeNull();
    expect(row).toContainElement(
      screen.getByRole("button", { name: "Add photo" }),
    );
    expect(
      screen
        .getByRole("button", { name: "Reset Images", hidden: true })
        .closest(".modal-footer"),
    ).toBeNull();
  });

  it("keeps a failed upload pending until a successful retry adds the image", async () => {
    const file = pending();
    const request = {
      query: AddImageDocument,
      variables: { imageData: { file, types: [], date: null } },
    };
    const { user } = renderForm(<Harness images={[]} />, {
      mocks: [
        ...vocabularyMocks,
        { request, error: new Error("Upload failed") },
        { request, result: { data: { imageCreate: image("b", []) } } },
      ],
    });
    await user.upload(screen.getByLabelText("Upload photo"), file);
    await screen.findByLabelText("Face");
    await user.click(await screen.findByRole("button", { name: "Add photo" }));
    await screen.findByText(/Upload failed/);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    expect(document.querySelectorAll(".ImageInput")).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Add photo" }));
    await waitFor(() =>
      expect(document.querySelectorAll(".ImageInput")).toHaveLength(1),
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("drops the file when the modal is cancelled", async () => {
    const { user } = renderForm(<Harness images={[]} />, {
      mocks: [...vocabularyMocks],
    });

    await user.upload(screen.getByLabelText("Upload photo"), pending());
    await screen.findByLabelText("Face");
    await user.click(screen.getByRole("button", { name: "Cancel" }));

    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    expect(screen.getByText("Upload photo")).toBeInTheDocument();
  });
});

describe("EditImages size warnings", () => {
  const sized = (
    id: string,
    [width, height]: [number, number],
    original?: [number, number],
    types: ImageTypeEnum[] = [],
  ): CroppableImageFragment => ({
    __typename: "Image" as const,
    id,
    url: `https://example.com/${id}.jpg`,
    width,
    height,
    types,
    date: null,
    organized: false,
    originalImage: original
      ? {
          __typename: "Image" as const,
          id: `${id}-original`,
          url: `https://example.com/${id}-original.jpg`,
          width: original[0],
          height: original[1],
        }
      : null,
  });

  it("flags a crop that threw away a usable original", async () => {
    renderForm(
      <Harness images={[sized("img-red", [400, 600], [1539, 2309])]} />,
      { mocks: [...vocabularyMocks] },
    );

    expect(await screen.findByText("Too small")).toBeInTheDocument();
    expect(screen.queryByText("Small")).toBeNull();
  });

  it("takes the Detail exemption from the image's label", async () => {
    renderForm(
      <Harness
        images={[
          sized(
            "img-detail",
            [400, 600],
            [1539, 2309],
            [ImageTypeEnum.SHOT_DETAIL],
          ),
        ]}
      />,
      { mocks: [...vocabularyMocks] },
    );

    await screen.findByText("400 x 600");
    expect(screen.queryByText(/small/i)).toBeNull();
  });
});
