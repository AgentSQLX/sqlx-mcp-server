import React, { useEffect, useState } from "react";
import { Tooltip } from "antd";

// Metadata is focusable so its meaning is available without a pointer.
export default function IconIndicator({ icon, label, warning = false }) {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return undefined;
    const dismiss = (event) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("keydown", dismiss, true);
    return () => document.removeEventListener("keydown", dismiss, true);
  }, [open]);
  return (
    <Tooltip title={label} trigger={["hover", "focus"]} open={open} onOpenChange={setOpen}>
      <span className={"icon-indicator" + (warning ? " icon-error" : "")} role="img" aria-label={label} tabIndex={0}>
        {icon}
      </span>
    </Tooltip>
  );
}
