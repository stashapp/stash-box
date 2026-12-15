import { fireEvent, waitFor } from "@testing-library/react";

// jsdom doesn't decode images. Supply the size a browser reports after applying EXIF.
export async function loadPreview(width: number, height: number) {
  const image = await waitFor(() => {
    const preview = document.querySelector<HTMLImageElement>(
      ".ImageEditor-preview img",
    );
    if (!preview) throw new Error("Waiting for image preview");
    return preview;
  });
  Object.defineProperties(image, {
    naturalWidth: { value: width, configurable: true },
    naturalHeight: { value: height, configurable: true },
  });
  fireEvent.load(image);
  return image.src;
}
