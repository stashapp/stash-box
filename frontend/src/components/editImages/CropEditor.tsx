import { useState } from "react";
import CropFrame, {
  CropFrameControls,
  type CropRect,
  cropPixels,
  judgedCropSizeVerdict,
  MAX_ZOOM,
} from "src/components/cropFrame";
import { cropTemplateHref } from "src/utils";
import type { ImageTypeGroup } from "./types";

interface Props {
  src: string;
  size: { width: number; height: number };
  selected?: ImageTypeGroup["types"][number];
  types: readonly string[];
  value: CropRect;
  onChange: (rect: CropRect) => void;
  expanded: boolean;
  onToggleExpand: () => void;
}

export default function CropEditor({
  src,
  size,
  selected,
  types,
  value,
  onChange,
  expanded,
  onToggleExpand,
}: Props) {
  const template = selected?.crop_template;
  const [zoom, setZoom] = useState(1);
  const [maxZoom, setMaxZoom] = useState(MAX_ZOOM);
  const frame = {
    naturalWidth: size.width,
    naturalHeight: size.height,
    aspectRatio: template?.aspect_ratio,
    value,
    onChange,
    zoom,
    onZoomChange: setZoom,
  };
  return (
    <div className="ImageEditor-card">
      <CropFrame
        {...frame}
        src={src}
        guides={template?.guides}
        fill={expanded}
        onZoomCeilingChange={setMaxZoom}
      />
      <CropFrameControls
        {...frame}
        maxZoom={maxZoom}
        expanded={expanded}
        onToggleExpand={onToggleExpand}
        sizeVerdict={judgedCropSizeVerdict(
          cropPixels(value, size.width, size.height),
          size,
          types,
        )}
        templateDownloadHref={
          template && selected ? cropTemplateHref(selected.key) : undefined
        }
      />
    </div>
  );
}
