import type { PointerEventHandler } from 'react';
import { Button, Tooltip } from 'antd';
import { HolderOutlined } from '@ant-design/icons';

interface Props {
  label: string;
  onPointerDown: PointerEventHandler<HTMLButtonElement>;
  onStep: (offset: number) => void;
  disabled: boolean;
}

export default function InboundOrderHandle({ label, onPointerDown, onStep, disabled }: Props) {
  return (
    <Tooltip title={label}>
      <Button
        type="text"
        size="small"
        className="inbound-order-handle"
        icon={<HolderOutlined aria-hidden />}
        aria-label={label}
        disabled={disabled}
        onPointerDown={onPointerDown}
        onKeyDown={(event) => {
          if (event.key !== 'ArrowUp' && event.key !== 'ArrowDown') return;
          event.preventDefault();
          onStep(event.key === 'ArrowUp' ? -1 : 1);
        }}
      />
    </Tooltip>
  );
}
