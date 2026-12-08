import { useState } from "react";

// Legacy image rows can store the dimensions before EXIF orientation.
// Keep measurements tied to the image when navigating a gallery.
export function useDisplayedImageSize(image?: {
  id: string;
  width: number;
  height: number;
}) {
  const [loaded, setLoaded] = useState<{
    id: string;
    width: number;
    height: number;
  }>();
  const onImageLoad = ({
    naturalWidth: width,
    naturalHeight: height,
  }: HTMLImageElement) => {
    if (image && width > 0 && height > 0)
      setLoaded({ id: image.id, width, height });
  };
  return {
    size: loaded && loaded.id === image?.id ? loaded : image,
    onImageLoad,
  };
}
