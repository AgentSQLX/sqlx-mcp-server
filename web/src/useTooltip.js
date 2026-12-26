import { useEffect, useRef, useState } from "react";
import { focusIsVisible } from "./focusVisible.mjs";

// useTooltip keeps the open state of a tooltip that names what it is on: open
// while the pointer is over it and while it has the keyboard's focus, and put
// away by Escape (WCAG 1.4.13). It returns the props of the Tooltip, and those
// of the element it wraps, which has to be one that can take the focus.
//
// Only the browser knows whose focus it is: :focus-visible matches after Tab
// but not after a click, and not when antd hands the focus back to the button
// that opened a dialog, unless the dialog was closed with the keyboard. antd's
// own focus trigger treats every focus alike, and would leave the name hanging
// over the page after a mouse user closed a dialog; its default trigger does
// not open on focus at all. So the open state is kept here.
//
// Escape hides the tooltip without moving the pointer or the focus. It stays
// hidden until what showed it, the pointer or the focus, has left and come
// back. onFocus and onBlur are the element's own handlers, called after.
export function useTooltip({ onFocus, onBlur } = {}) {
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const holder = useRef(null);
  const wanted = hovered || focused;
  // An element can lose the focus without a blur: it is replaced, as a button
  // is by its wrapper when it is disabled, or its dialog is closed. Nothing
  // would then tell the tooltip, and it would hang over the page. Whenever the
  // owner is drawn again, the focus is checked where it really is.
  useEffect(() => {
    if (focused && holder.current !== document.activeElement) setFocused(false);
  });
  useEffect(() => {
    if (!wanted) {
      setDismissed(false);
      return undefined;
    }
    const dismiss = (event) => {
      if (event.key !== "Escape") return;
      setDismissed(true);
      // Tooltip tells of a pointer that leaves only while its tooltip is open,
      // and this one has just been closed. A pointer kept here would never be
      // let go of: the keyboard would get no tooltip and this listener would
      // stay. The pointer is told again when it comes back.
      setHovered(false);
    };
    // In the capture phase: a dialog that closes on Escape keeps the key from
    // reaching anything that listens after it.
    document.addEventListener("keydown", dismiss, true);
    return () => document.removeEventListener("keydown", dismiss, true);
  }, [wanted]);
  return {
    tooltip: {
      open: wanted && !dismissed,
      onOpenChange: (open) => {
        setHovered(open);
        if (open) setDismissed(false);
      },
    },
    target: {
      onFocus: (event) => {
        holder.current = event.target;
        setFocused(focusIsVisible(event.target));
        onFocus?.(event);
      },
      onBlur: (event) => {
        setFocused(false);
        onBlur?.(event);
      },
    },
  };
}
