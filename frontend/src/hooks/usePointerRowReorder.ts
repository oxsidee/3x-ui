import { useCallback, useLayoutEffect, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent, RefObject } from 'react';

export interface PointerRowDrop<TKey extends string | number> {
  from: TKey;
  to: TKey;
  after: boolean;
}

interface PointerRowDrag<TKey extends string | number> {
  from: TKey;
  to: TKey | null;
  after: boolean;
}

interface PointerRowReorderOptions<TKey extends string | number> {
  containerRef: RefObject<HTMLElement | null>;
  getRowKey: (row: HTMLElement, from: TKey) => TKey | null;
  rowSelector?: (from: TKey) => string;
  preview?: boolean;
  disabled?: boolean;
  isNoop?: (drop: PointerRowDrop<TKey>) => boolean;
  onDrop: (drop: PointerRowDrop<TKey>) => void;
}

function findScrollParent(start: HTMLElement | null, doc: Document) {
  for (let parent = start; parent; parent = parent.parentElement) {
    const overflow = doc.defaultView?.getComputedStyle(parent).overflowY;
    if (
      (overflow === 'auto' || overflow === 'scroll') &&
      parent.scrollHeight > parent.clientHeight
    ) {
      return parent;
    }
  }
  return doc.scrollingElement;
}

// Rows expose data-row-key; consumers retain their own insertion and persistence rules.
export function usePointerRowReorder<TKey extends string | number>(
  options: PointerRowReorderOptions<TKey>,
) {
  const [drag, setDrag] = useState<PointerRowDrag<TKey> | null>(null);
  const latest = useRef(options);
  const cleanupRef = useRef<(() => void) | null>(null);

  useLayoutEffect(() => {
    latest.current = options;
    if (cleanupRef.current && options.disabled) {
      cleanupRef.current();
      setDrag(null);
    }
  }, [options]);
  useLayoutEffect(() => () => cleanupRef.current?.(), []);

  const onPointerDown = useCallback((from: TKey, event: ReactPointerEvent<Element>) => {
    const current = latest.current;
    if (current.disabled || cleanupRef.current || event.isPrimary === false || event.button !== 0)
      return;
    event.preventDefault();
    const handle = event.currentTarget;
    const doc = handle.ownerDocument;
    const pointerId = event.pointerId;
    const startY = event.clientY;
    let active = false;
    let lastDrop: PointerRowDrop<TKey> | null = null;
    const view = doc.defaultView;
    const scroller = current.preview ? findScrollParent(current.containerRef.current, doc) : null;
    let pointer: PointerEvent | null = null;
    let scrollFrame = 0;

    const targetAt = (e: PointerEvent): PointerRowDrop<TKey> | null => {
      const config = latest.current;
      const row = doc
        .elementFromPoint(e.clientX, e.clientY)
        ?.closest<HTMLElement>(config.rowSelector?.(from) ?? '[data-row-key]');
      if (!row || !config.containerRef.current?.contains(row)) return null;
      const to = config.getRowKey(row, from);
      if (to === null) return null;
      if (config.preview && from === to) return lastDrop;
      const rect = row.getBoundingClientRect();
      return { from, to, after: e.clientY > rect.top + rect.height / 2 };
    };
    const updatePreview = (e: PointerEvent) => {
      lastDrop = targetAt(e);
      setDrag(lastDrop ?? { from, to: null, after: false });
    };
    const scrollOnEdge = () => {
      scrollFrame = 0;
      if (!pointer || !scroller || !view || scroller.scrollHeight <= scroller.clientHeight) return;
      const bounds = scroller === doc.scrollingElement ? null : scroller.getBoundingClientRect();
      const top = Math.max(0, bounds?.top ?? 0);
      const bottom = Math.min(view.innerHeight, bounds?.bottom ?? view.innerHeight);
      const edge = 40;
      const offset =
        pointer.clientY < top + edge
          ? pointer.clientY - (top + edge)
          : Math.max(0, pointer.clientY - (bottom - edge));
      const previous = scroller.scrollTop;
      scroller.scrollTop += Math.max(-18, Math.min(18, offset));
      if (scroller.scrollTop === previous) return;
      updatePreview(pointer);
      scrollFrame = view.requestAnimationFrame(scrollOnEdge);
    };
    const move = (e: PointerEvent) => {
      if (e.pointerId !== pointerId || (!active && Math.abs(e.clientY - startY) < 5)) return;
      active = true;
      pointer = e;
      updatePreview(e);
      if (!scrollFrame && scroller && view) scrollFrame = view.requestAnimationFrame(scrollOnEdge);
    };
    const cleanup = () => {
      doc.removeEventListener('pointermove', move);
      doc.removeEventListener('pointerup', up);
      doc.removeEventListener('pointercancel', cancel);
      handle.removeEventListener('lostpointercapture', cancel);
      if (scrollFrame) view?.cancelAnimationFrame(scrollFrame);
      cleanupRef.current = null;
      try {
        if (handle.hasPointerCapture?.(pointerId)) handle.releasePointerCapture(pointerId);
      } catch {
        // Capture may already be released when the handle is detached.
      }
    };
    const cancel = (e: Event) => {
      if (!('pointerId' in e) || e.pointerId !== pointerId) return;
      cleanup();
      setDrag(null);
    };
    const up = (e: PointerEvent) => {
      if (e.pointerId !== pointerId) return;
      const drop =
        active && latest.current.containerRef.current?.contains(handle) ? targetAt(e) : null;
      cleanup();
      setDrag(null);
      const config = latest.current;
      if (!drop || config.disabled || drop.from === drop.to || config.isNoop?.(drop)) return;
      config.onDrop(drop);
    };

    cleanupRef.current = cleanup;
    doc.addEventListener('pointermove', move);
    doc.addEventListener('pointerup', up);
    doc.addEventListener('pointercancel', cancel);
    if (!current.preview) {
      handle.addEventListener('lostpointercapture', cancel);
      try {
        handle.setPointerCapture?.(pointerId);
      } catch {
        return;
      }
    }
  }, []);

  return { drag, onPointerDown };
}
