import cx from "classnames";
import {
  type FC,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  useMemo,
} from "react";
import { type CropGuide, CropGuideAxisEnum } from "src/graphql";

import CropOverlay, { primaryAnchors } from "./CropOverlay";
import {
  type CropPin,
  type CropRect,
  type Handle,
  largestCenteredRect,
  moveRect,
  refitRect,
  resizeRect,
  rotatedSize,
} from "./geometry";
import { useCropDrag } from "./useCropDrag";
import { useCropViewport } from "./useCropViewport";

const CLASSNAME = "CropFrame";
const EMPTY_GUIDES: CropGuide[] = [];

const HANDLES: Handle[] = ["nw", "ne", "sw", "se"];
const ROTATE_ZONES = ["n", "ne", "e", "se", "s", "sw", "w", "nw"] as const;
const ROTATE_ZONE_NAME: Record<(typeof ROTATE_ZONES)[number], string> = {
  n: "top edge",
  ne: "top-right corner",
  e: "right edge",
  se: "bottom-right corner",
  s: "bottom edge",
  sw: "bottom-left corner",
  w: "left edge",
  nw: "top-left corner",
};

const MAX_ANGLE = 90;

const clamp = (value: number, low: number, high: number) =>
  Math.min(Math.max(value, low), high);

const angleTo = (
  origin: { x: number; y: number },
  point: { x: number; y: number },
) => (Math.atan2(point.y - origin.y, point.x - origin.x) * 180) / Math.PI;

const angleDelta = (from: number, to: number) =>
  ((((to - from + 180) % 360) + 360) % 360) - 180;

interface CropFrameProps {
  // Object URL of the image being cropped
  src: string;
  naturalWidth: number;
  naturalHeight: number;
  /** Width over height to lock the frame to, or undefined to drag freely */
  aspectRatio?: number;
  guides?: CropGuide[];
  value: CropRect;
  onChange: (rect: CropRect) => void;
  fill?: boolean;
  zoom?: number;
  onZoomChange?: (zoom: number) => void;
  onZoomCeilingChange?: (ceiling: number) => void;
}

const CropFrame: FC<CropFrameProps> = ({
  src,
  naturalWidth,
  naturalHeight,
  aspectRatio,
  guides = EMPTY_GUIDES,
  value,
  onChange,
  fill = false,
  zoom = 1,
  onZoomChange,
  onZoomCeilingChange,
}) => {
  const { stage, setViewport, frameAreaAspect } = useCropViewport(
    value,
    zoom,
    onZoomChange,
    onZoomCeilingChange,
  );
  const { gesture, drag, handlers } = useCropDrag(stage, onChange);

  // The stage is the rotated image's bounding box, as on the server
  const rotated = rotatedSize(naturalWidth, naturalHeight, value.angle);
  const imageAspect = rotated.width / rotated.height;

  const startMove = (event: ReactPointerEvent<HTMLElement>) => {
    const from = value;
    drag(event, (dx, dy) => moveRect(from, dx, dy));
  };

  const pin = useMemo((): CropPin | undefined => {
    const anchors = [...primaryAnchors(guides)];
    const guide =
      anchors.find((g) => g.axis === CropGuideAxisEnum.Y) ?? anchors[0];
    return guide
      ? {
          axis: guide.axis === CropGuideAxisEnum.Y ? "y" : "x",
          position: guide.position,
        }
      : undefined;
  }, [guides]);

  const startResize = (
    event: ReactPointerEvent<HTMLElement>,
    handle: Handle,
  ) => {
    const from = value;

    drag(event, (dx, dy, shift) =>
      resizeRect({
        rect: from,
        handle,
        dx,
        dy,
        targetAspect: aspectRatio,
        imageAspect,
        pin: shift ? pin : undefined,
      }),
    );
  };

  const startRotate = (event: ReactPointerEvent<HTMLElement>) => {
    const from = value;
    const box = stage.current?.getBoundingClientRect();
    if (!box) {
      return;
    }

    const centre = {
      x: box.left + box.width / 2,
      y: box.top + box.height / 2,
    };
    const startClientX = event.clientX;
    const startClientY = event.clientY;
    const startAngle = angleTo(centre, { x: startClientX, y: startClientY });

    drag(
      event,
      (dx, dy) => {
        const point = {
          x: startClientX + dx * box.width,
          y: startClientY + dy * box.height,
        };
        const angle = clamp(
          from.angle + angleDelta(startAngle, angleTo(centre, point)),
          -MAX_ANGLE,
          MAX_ANGLE,
        );
        const turned = rotatedSize(naturalWidth, naturalHeight, angle);
        return refitRect(
          { ...from, angle },
          aspectRatio,
          turned.width / turned.height,
        );
      },
      "rotate",
    );
  };

  // Arrow keys nudge the frame for fine adjustment
  const nudge = (
    event: ReactKeyboardEvent<HTMLButtonElement>,
    handle?: Handle,
  ) => {
    const step = event.shiftKey ? 0.05 : 0.005;
    const by: Record<string, [number, number]> = {
      ArrowLeft: [-step, 0],
      ArrowRight: [step, 0],
      ArrowUp: [0, -step],
      ArrowDown: [0, step],
    };
    const delta = by[event.key];
    if (!delta) {
      return;
    }

    event.preventDefault();
    const [dx, dy] = delta;
    onChange(
      handle
        ? resizeRect({
            rect: value,
            handle,
            dx,
            dy,
            targetAspect: aspectRatio,
            imageAspect,
          })
        : moveRect(value, dx, dy),
    );
  };

  // The frame and the shade behind it describe the same rectangle from either side of the clip
  const frameRect = {
    left: `${value.x * 100}%`,
    top: `${value.y * 100}%`,
    width: `${value.width * 100}%`,
    height: `${value.height * 100}%`,
  };

  // Fill mode fits the rotated image to the measured frame area, as FittedOverlay does; unmeasured draws at
  // the image's own aspect
  const fitted = fill
    ? largestCenteredRect(imageAspect, frameAreaAspect ?? imageAspect)
    : undefined;

  const stageContent = (
    <>
      <div className={`${CLASSNAME}-clip`}>
        <img
          className={`${CLASSNAME}-image`}
          src={src}
          alt=""
          draggable={false}
          style={{
            width: `${(naturalWidth / rotated.width) * 100}%`,
            height: `${(naturalHeight / rotated.height) * 100}%`,
            transform: `translate(-50%, -50%) rotate(${value.angle}deg)`,
          }}
        />
        <div className={`${CLASSNAME}-shade`} style={frameRect} />
      </div>

      <div
        className={cx(`${CLASSNAME}-frame`, {
          [`${CLASSNAME}-frame-dragging`]: gesture === "frame",
        })}
        style={frameRect}
      >
        <CropOverlay guides={guides} pinHint />

        <button
          type="button"
          className={`${CLASSNAME}-grip`}
          aria-label="Crop frame, arrow keys to move"
          onPointerDown={startMove}
          onKeyDown={nudge}
        />

        {HANDLES.map((handle) => (
          <button
            key={handle}
            type="button"
            className={cx(
              `${CLASSNAME}-handle`,
              `${CLASSNAME}-handle-${handle}`,
            )}
            aria-label={`Resize ${handle}`}
            onPointerDown={(event) => startResize(event, handle)}
            onKeyDown={(event) => nudge(event, handle)}
          />
        ))}
      </div>

      {ROTATE_ZONES.map((point) => (
        <button
          key={`rotate-${point}`}
          type="button"
          className={cx(
            `${CLASSNAME}-rotate-zone`,
            `${CLASSNAME}-rotate-zone-${point}`,
            { [`${CLASSNAME}-rotate-zone-active`]: gesture === "rotate" },
          )}
          aria-label={`Rotate the image from its ${ROTATE_ZONE_NAME[point]}`}
          onPointerDown={startRotate}
        />
      ))}
    </>
  );

  return (
    <div className={cx(CLASSNAME, { [`${CLASSNAME}-fill`]: fill })}>
      <div
        className={cx(
          fill ? `${CLASSNAME}-frame-area` : `${CLASSNAME}-scroll`,
          {
            [`${CLASSNAME}-pannable`]: zoom > 1,
            [`${CLASSNAME}-panning`]: gesture === "pan",
          },
        )}
        ref={setViewport}
        {...handlers}
      >
        <div
          className={fill ? `${CLASSNAME}-canvas` : undefined}
          style={
            fill
              ? { width: `${zoom * 100}%`, height: `${zoom * 100}%` }
              : undefined
          }
        >
          <div
            className={`${CLASSNAME}-stage`}
            ref={stage}
            style={
              fitted
                ? {
                    left: `${fitted.x * 100}%`,
                    top: `${fitted.y * 100}%`,
                    width: `${fitted.width * 100}%`,
                    height: `${fitted.height * 100}%`,
                    visibility:
                      frameAreaAspect === undefined ? "hidden" : undefined,
                  }
                : {
                    aspectRatio: `${rotated.width} / ${rotated.height}`,
                    width: `${zoom * 100}%`,
                    maxWidth: `calc(var(--stage-max-height) * ${rotated.width / rotated.height} * ${zoom})`,
                    maxHeight: zoom > 1 ? "none" : undefined,
                  }
            }
          >
            {stageContent}
          </div>
        </div>
      </div>
    </div>
  );
};

export default CropFrame;
