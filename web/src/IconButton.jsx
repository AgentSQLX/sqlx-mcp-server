import React from "react";
import { Button, Tooltip } from "antd";
import { useTooltip } from "./useTooltip.js";

// IconButton is a button that shows only an icon. label is its name for
// screen readers (aria-label) and, for everyone else, a tooltip. A button
// without a name could not be told apart from its neighbours, so a missing
// label is an error, not a blank button.
//
// The tooltip is open while the pointer is over the button and while the
// button has the keyboard's focus, and Escape puts it away; useTooltip says
// how.
//
// Which events a disabled button gets is left to the browser. Some give it
// none, and none to what is inside it either, so a tooltip that listens to the
// button never opens. antd does not cover for this: its Tooltip listens to
// pointer events, which Chromium and WebKit deliver to a disabled button, and
// to mouse events, some of which React withholds from one, mouseenter among
// them. A disabled button is therefore wrapped in a span that listens in its
// place, and style.css lets the pointer through the button to the span.
export default function IconButton({ icon, label, onFocus, onBlur, ...props }) {
  const { tooltip, target } = useTooltip({ onFocus, onBlur });
  if (!label) throw new Error("IconButton needs a label");
  const button = (
    <Button aria-label={label} icon={icon} {...props} {...target} />
  );
  return (
    <Tooltip title={label} {...tooltip}>
      {props.disabled ? (
        <span className="icon-button-disabled">{button}</span>
      ) : (
        button
      )}
    </Tooltip>
  );
}
