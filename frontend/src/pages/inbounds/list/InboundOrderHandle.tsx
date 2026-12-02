import { useRef, type DragEvent, type PointerEvent } from 'react';
import { Button, Tooltip } from 'antd';
import { HolderOutlined } from '@ant-design/icons';

interface Props {
  label: string;
  targetSelector: string;
  onDrag: (event: DragEvent) => void;
  onTarget: (target: HTMLElement) => void;
  onStep: (offset: number) => void;
  disabled: boolean;
}

export default function InboundOrderHandle({
  label,
  targetSelector,
  onDrag,
  onTarget,
  onStep,
  disabled,
}: Props) {
  const start = useRef<{ x: number; y: number } | null>(null);

  const endTouch = (event: PointerEvent<HTMLButtonElement>) => {
    const origin = start.current;
    start.current = null;
    if (!origin || Math.hypot(event.clientX - origin.x, event.clientY - origin.y) < 8) return;
    const target = document.elementFromPoint(event.clientX, event.clientY)?.closest(targetSelector);
    if (target instanceof HTMLElement) onTarget(target);
  };

  return (
    <Tooltip title={label}>
      <Button
        type="text"
        size="small"
        className="inbound-order-handle"
        icon={<HolderOutlined aria-hidden />}
        aria-label={label}
        disabled={disabled}
        draggable={!disabled}
        onDragStart={onDrag}
        onPointerDown={(event) => {
          if (event.pointerType === 'mouse') return;
          start.current = { x: event.clientX, y: event.clientY };
          event.currentTarget.setPointerCapture(event.pointerId);
        }}
        onPointerUp={endTouch}
        onPointerCancel={() => {
          start.current = null;
        }}
        onKeyDown={(event) => {
          if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
          event.preventDefault();
          onStep(event.key === 'ArrowUp' ? -1 : 1);
        }}
      />
    </Tooltip>
  );
}
