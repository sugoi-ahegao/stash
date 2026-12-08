import React, { useCallback, useState } from "react";
import { Button } from "react-bootstrap";
import { useIntl } from "react-intl";
import { faEye, faEyeSlash } from "@fortawesome/free-solid-svg-icons";
import { DisplayMode } from "src/models/list-filter/types";
import { Icon } from "../Shared/Icon";
import { readRemembered, writeRemembered } from "./viewDefaults";
import { View } from "./views";

// Scene lists can hide their card thumbnails, leaving the text. Hidden is the
// default. The choice is remembered per list on this device, with the rest of
// the list's look (viewDefaults.ts): the landing page and the scenes page keep
// their own, and all studios share one.
export function useShowThumbnails(
  view: View | undefined
): [boolean, (show: boolean) => void] {
  const read = () => (view && readRemembered(view).showThumbnails) ?? false;
  const [state, setState] = useState(() => ({ view, show: read() }));
  const show = state.view === view ? state.show : read();

  const setShow = useCallback(
    (v: boolean) => {
      if (!view) return;
      writeRemembered(view, { showThumbnails: v });
      setState({ view, show: v });
    },
    [view]
  );

  return [show, setShow];
}

export interface IThumbnailToggleProps {
  showThumbnails?: boolean;
  onSetShowThumbnails?: (v: boolean) => void;
}

// The toolbar button, shown in the display modes that have thumbnails to hide.
export const ThumbnailToggle: React.FC<
  IThumbnailToggleProps & { displayMode: DisplayMode }
> = ({ showThumbnails, onSetShowThumbnails, displayMode }) => {
  const intl = useIntl();

  if (!onSetShowThumbnails || showThumbnails === undefined) return null;
  if (displayMode !== DisplayMode.Grid) return null;

  return (
    <Button
      className="thumbnail-toggle"
      variant="secondary"
      active={!showThumbnails}
      title={intl.formatMessage({
        id: showThumbnails
          ? "actions.hide_thumbnails"
          : "actions.show_thumbnails",
      })}
      onClick={() => onSetShowThumbnails(!showThumbnails)}
    >
      <Icon icon={showThumbnails ? faEye : faEyeSlash} />
    </Button>
  );
};
