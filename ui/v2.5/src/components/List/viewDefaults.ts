import { useCallback, useEffect, useState } from "react";
import { isEqual } from "lodash-es";
import { SortDirectionEnum } from "src/core/generated-graphql";
import { IViewDefaults, ListFilterModel } from "src/models/list-filter/filter";
import { DisplayMode } from "src/models/list-filter/types";
import { View } from "./views";
import { ILook, ILookChange } from "./filterHistory";

// fork: how a list looks (sort, view, zoom, page size) belongs to the list and
// this device, not to a saved filter. Every list with a View remembers whichever
// of these is changed on it, under a key of its own: all studios share
// "studio_scenes", which is apart from "scenes".

// a list starts from its built-in defaults, except where it's listed here
const SCENE_LOOK: Partial<IViewDefaults> = {
  displayMode: DisplayMode.Grid,
  zoomIndex: 4,
  itemsPerPage: 20,
};
const SCENE_DEFAULTS: Partial<IViewDefaults> = {
  ...SCENE_LOOK,
  sortBy: "created_at",
  sortDirection: SortDirectionEnum.Desc,
};

const PAGE_DEFAULTS: Partial<Record<View, Partial<IViewDefaults>>> = {
  [View.Scenes]: SCENE_DEFAULTS,
  [View.Landing]: SCENE_DEFAULTS,
  [View.PerformerScenes]: SCENE_DEFAULTS,
  [View.StudioScenes]: SCENE_DEFAULTS,
  [View.TagScenes]: SCENE_DEFAULTS,
  // a group's scenes stay in the group's own order
  [View.GroupScenes]: SCENE_LOOK,
};

interface IRemembered extends Partial<IViewDefaults> {
  // scene lists only, the front page's included (ThumbnailToggle.tsx)
  showThumbnails?: boolean;
}

// plain localStorage, not the "interface" local forage: this has to be read
// before the first query, and that hook's instances overwrite each other
const storageKey = (view: View) => `stash-list-view.${view}`;

export function readRemembered(view: View): IRemembered {
  try {
    return JSON.parse(localStorage.getItem(storageKey(view)) ?? "{}") ?? {};
  } catch {
    return {};
  }
}

export function writeRemembered(view: View, changed: IRemembered) {
  const remembered = { ...readRemembered(view), ...changed };
  localStorage.setItem(storageKey(view), JSON.stringify(remembered));
  return remembered;
}

function changes(
  from: ListFilterModel,
  to: ListFilterModel
): Partial<IViewDefaults> {
  const ret: Partial<IViewDefaults> = {};
  if (to.sortBy !== from.sortBy || to.sortDirection !== from.sortDirection) {
    ret.sortBy = to.sortBy;
    ret.sortDirection = to.sortDirection;
  }
  if (to.displayMode !== from.displayMode) ret.displayMode = to.displayMode;
  if (to.zoomIndex !== from.zoomIndex) ret.zoomIndex = to.zoomIndex;
  if (to.itemsPerPage !== from.itemsPerPage) {
    ret.itemsPerPage = to.itemsPerPage;
  }
  return ret;
}

function startingValues(view: View): Partial<IViewDefaults> {
  const { showThumbnails, ...remembered } = readRemembered(view);
  return { ...PAGE_DEFAULTS[view], ...remembered };
}

const LOOK_KEYS = ["sortBy", "sortDirection", "displayMode"] as const;

function readLook(view: View): ILook {
  const remembered = readRemembered(view);
  const look: ILook = {};
  for (const k of LOOK_KEYS) {
    if (remembered[k] !== undefined)
      Object.assign(look, { [k]: remembered[k] });
  }
  return look;
}

// What this list sets over its built-in defaults (its page defaults with what
// this device remembers over them), or undefined for a list that keeps
// upstream's behaviour. remember() takes a change made on the page and returns
// the sort and view remembered before and after it; a filter otherwise read
// from the URL mustn't go through it. restore() puts back the sort and view an
// entry Back or Forward went to was showing with.
export function useViewDefaults(view: View | undefined) {
  const [defaults, setDefaults] = useState(() =>
    view ? startingValues(view) : undefined
  );

  const remember = useCallback(
    (from: ListFilterModel, to: ListFilterModel): ILookChange | undefined => {
      if (!view) return undefined;
      const before = readLook(view);
      const changed = changes(from, to);
      if (Object.keys(changed).length === 0) return { before, after: before };

      writeRemembered(view, changed);
      setDefaults(startingValues(view));
      return { before, after: readLook(view) };
    },
    [view]
  );

  const restore = useCallback(
    (look: ILook | undefined) => {
      if (!view || !look || isEqual(look, readLook(view))) return;
      const remembered = readRemembered(view);
      for (const k of LOOK_KEYS) delete remembered[k];
      localStorage.setItem(
        storageKey(view),
        JSON.stringify({ ...remembered, ...look })
      );
      setDefaults(startingValues(view));
    },
    [view]
  );

  return { defaults, remember, restore };
}

// The live filter carries the list's defaults as they are now, not as they
// were when the list mounted: a URL that leaves out the view or page size (a
// tag's link) falls back to them. Only the defaults change, not the filter's
// own values.
export function useFilterFollowsDefaults(
  defaults: IViewDefaults | undefined,
  setFilter: React.Dispatch<React.SetStateAction<ListFilterModel>>
) {
  useEffect(() => {
    if (!defaults) return;
    setFilter((prev) => {
      if (isEqual(prev.viewDefaults, defaults)) return prev;
      const next = prev.clone();
      next.viewDefaults = defaults;
      return next;
    });
  }, [defaults, setFilter]);
}
