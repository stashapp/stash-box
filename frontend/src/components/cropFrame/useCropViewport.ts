import { useCallback, useEffect, useLayoutEffect, useRef } from "react";
import { useMeasuredAspect } from "src/hooks";
import type { CropRect } from "./geometry";
import { stepZoom, zoomCeiling } from "./zoom";

export const panRoom = (view: HTMLElement, box: HTMLElement) => ({
  left: Math.max(0, box.offsetLeft + box.offsetWidth - view.clientWidth),
  top: Math.max(0, box.offsetTop + box.offsetHeight - view.clientHeight),
});

export function useCropViewport(
  value: CropRect,
  zoom: number,
  onZoomChange?: (zoom: number) => void,
  onZoomCeilingChange?: (ceiling: number) => void,
) {
  const stage = useRef<HTMLDivElement>(null);
  const scroll = useRef<HTMLDivElement | null>(null);
  const { ref: measureFrameArea, aspect: frameAreaAspect } =
    useMeasuredAspect();
  const setViewport = useCallback(
    (element: HTMLDivElement | null) => {
      scroll.current = element;
      measureFrameArea(element);
    },
    [measureFrameArea],
  );
  // Re-centre on the frame when the zoom changes, and only then, so it does not fight the pointer
  // biome-ignore lint/correctness/useExhaustiveDependencies: keyed on zoom alone by design
  useLayoutEffect(() => {
    const view = scroll.current;
    const box = stage.current;
    if (!view || !box) {
      return;
    }
    const centreX =
      box.offsetLeft + (value.x + value.width / 2) * box.offsetWidth;
    const centreY =
      box.offsetTop + (value.y + value.height / 2) * box.offsetHeight;
    const room = panRoom(view, box);
    view.scrollLeft = Math.min(centreX - view.clientWidth / 2, room.left);
    view.scrollTop = Math.min(centreY - view.clientHeight / 2, room.top);
  }, [zoom]);

  const measureCurrent = useRef<() => void>();
  const reported = useRef<number>();
  useLayoutEffect(() => {
    const view = scroll.current;
    const box = stage.current;
    if (!view || !box) {
      return;
    }

    const measure = () => {
      const ceiling = zoomCeiling(
        zoom,
        {
          width: value.width * box.offsetWidth,
          height: value.height * box.offsetHeight,
        },
        { width: view.clientWidth, height: view.clientHeight },
      );

      // A hair of tolerance: a whole-pixel measurement against a fractional zoom would loop
      if (onZoomChange && zoom > ceiling * 1.005) onZoomChange(ceiling);

      if (onZoomCeilingChange && reported.current !== ceiling) {
        reported.current = ceiling;
        onZoomCeilingChange(ceiling);
      }
    };
    measureCurrent.current = measure;
    measure();
  }, [zoom, value.width, value.height, onZoomChange, onZoomCeilingChange]);

  useLayoutEffect(() => {
    const view = scroll.current;
    const box = stage.current;
    if (!view || !box) return;
    const observer = new ResizeObserver(() => measureCurrent.current?.());
    observer.observe(view);
    observer.observe(box);
    return () => observer.disconnect();
  }, []);

  // A native non-passive listener, since React's delegated wheel handler ignores preventDefault
  useEffect(() => {
    const view = scroll.current;
    if (!view || !onZoomChange) {
      return;
    }
    const wheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) {
        return;
      }
      event.preventDefault();
      onZoomChange(stepZoom(zoom, event.deltaY < 0 ? 1 : -1));
    };
    view.addEventListener("wheel", wheel, { passive: false });
    return () => view.removeEventListener("wheel", wheel);
  }, [zoom, onZoomChange]);

  return { stage, setViewport, frameAreaAspect };
}
