import {
  type PointerEvent,
  type RefObject,
  useEffect,
  useRef,
  useState,
} from "react";
import type { CropRect } from "./geometry";
import { panRoom } from "./useCropViewport";

type Gesture = "pan" | "frame" | "rotate";
type Move = (event: PointerEvent<HTMLElement>) => void;
type Drag = {
  id: number;
  kind: Gesture;
  move: Move;
  latest: PointerEvent<HTMLElement>;
  frame?: number;
};

// Every gesture measures from the initial press so clamping at a boundary
// doesn't accumulate drift. Capture keeps moves bubbling to the viewport.
export function useCropDrag(
  stage: RefObject<HTMLDivElement>,
  onChange: (rect: CropRect) => void,
) {
  const [gesture, setGesture] = useState<Gesture>();
  const active = useRef<Drag>();

  useEffect(
    () => () => {
      const frame = active.current?.frame;
      if (frame !== undefined) cancelAnimationFrame(frame);
    },
    [],
  );

  function start(event: PointerEvent<HTMLElement>, kind: Gesture, move: Move) {
    if (event.button !== 0 || active.current) return;
    event.preventDefault();
    event.stopPropagation();
    event.currentTarget.setPointerCapture(event.pointerId);
    active.current = { id: event.pointerId, kind, move, latest: event };
    setGesture(kind);
  }

  function pan(event: PointerEvent<HTMLDivElement>) {
    const view = event.currentTarget;
    if (!stage.current || (event.target as Element).closest("button")) return;
    const room = panRoom(view, stage.current);
    if (room.left < 1 && room.top < 1) return;
    const left = view.scrollLeft + event.clientX;
    const top = view.scrollTop + event.clientY;
    start(event, "pan", (e) => {
      view.scrollLeft = Math.min(Math.max(0, left - e.clientX), room.left);
      view.scrollTop = Math.min(Math.max(0, top - e.clientY), room.top);
    });
  }

  function drag(
    event: PointerEvent<HTMLElement>,
    apply: (dx: number, dy: number, shift: boolean) => CropRect,
    kind: "frame" | "rotate" = "frame",
  ) {
    const box = stage.current?.getBoundingClientRect();
    if (!box?.width || !box.height) return;
    const { clientX, clientY } = event;
    start(event, kind, (e) =>
      onChange(
        apply(
          (e.clientX - clientX) / box.width,
          (e.clientY - clientY) / box.height,
          e.shiftKey,
        ),
      ),
    );
  }

  function move(event: PointerEvent<HTMLElement>) {
    const current = active.current;
    if (!current || current.id !== event.pointerId) return;
    if (current.kind === "pan") {
      current.move(event);
      return;
    }
    // Only render the latest position in a frame.
    current.latest = event;
    if (current.frame !== undefined) return;
    current.frame = requestAnimationFrame(() => {
      current.frame = undefined;
      current.move(current.latest);
    });
  }

  function finish(event: PointerEvent<HTMLElement>) {
    const current = active.current;
    if (!current || current.id !== event.pointerId) return;
    if (current.frame !== undefined) {
      cancelAnimationFrame(current.frame);
      current.move(current.latest);
    }
    active.current = undefined;
    setGesture(undefined);
  }

  return {
    gesture,
    drag,
    handlers: {
      onPointerDown: pan,
      onPointerMove: move,
      onPointerUp: finish,
      onPointerCancel: finish,
      onLostPointerCapture: finish,
    },
  };
}
