import {
  savedFilterFields,
  useConfigureUISetting,
  useFindSavedFilters,
  useSaveFilter,
} from "src/core/StashService";
import {
  FilterMode,
  SavedFilterDataFragment,
} from "src/core/generated-graphql";
import { useConfigurationContext } from "src/hooks/Config";
import { ListFilterModel } from "src/models/list-filter/filter";
import { emptyCriteriaKey, loadedCriteriaKey } from "./activeSavedFilter";
import { View } from "./views";

// fork: a page's default filter is a copy of a filter's fields in the UI
// config (upstream's), plus the id of the saved filter it follows, if any.
// See docs/decisions/0017-default-filter-follows.md.

export type DefaultFilterCopy = SavedFilterDataFragment & {
  savedFilterId?: string;
};

type Copies = Partial<Record<View, DefaultFilterCopy | null>>;

// the saved filter a default copy is: the one it's linked to while their search
// and criteria still match, else any that matches. None means "unsaved". An
// empty copy is only ever the saved filter it's linked to: any empty one would
// otherwise match it.
export function savedFilterOfDefault(
  filter: ListFilterModel,
  copy: DefaultFilterCopy,
  savedFilters: SavedFilterDataFragment[]
) {
  const key = loadedCriteriaKey(filter, copy);
  if (key === undefined) return undefined;

  const matches = (f: SavedFilterDataFragment) =>
    loadedCriteriaKey(filter, f) === key;

  const linked = savedFilters.find(
    (f) => f.id === copy.savedFilterId && matches(f)
  );
  if (linked || key === emptyCriteriaKey(filter)) return linked;
  return savedFilters.find(matches);
}

export function defaultCopyOfSaved(f: SavedFilterDataFragment) {
  const { find_filter, object_filter, mode } = savedFilterFields(f);
  return {
    mode,
    find_filter: { q: find_filter?.q ?? "" },
    object_filter,
    savedFilterId: f.id,
  };
}

export function defaultCopyOfFilter(
  filter: ListFilterModel,
  savedFilterId?: string
) {
  const copy = filter.clone();
  return {
    mode: copy.mode,
    find_filter: { q: copy.searchTerm },
    object_filter: copy.makeSavedFilter(),
    ...(savedFilterId ? { savedFilterId } : {}),
  };
}

export function useDefaultFilterCopies(mode: FilterMode) {
  const { configuration } = useConfigurationContext();
  const [saveUISetting] = useConfigureUISetting();
  const { data } = useFindSavedFilters(mode);

  const copies = (configuration?.ui.defaultFilters ?? {}) as Copies;

  // null clears the page's default
  function setDefault(view: View, value: object | null) {
    return saveUISetting({
      variables: { key: `defaultFilters.${view}`, value },
    });
  }

  // every page whose default is this saved filter: all studios' Scenes tabs
  // are one, the Scenes page another
  function viewsDefaultingTo(filter: ListFilterModel, id: string) {
    const savedFilters = data?.findSavedFilters ?? [];
    return (Object.keys(copies) as View[]).filter((view) => {
      const copy = copies[view];
      return (
        copy?.mode === filter.mode &&
        savedFilterOfDefault(filter, copy, savedFilters)?.id === id
      );
    });
  }

  return { copies, setDefault, viewsDefaultingTo };
}

// useSaveFilter, but overwriting a saved filter rewrites the defaults that are
// it. Resolves to the saved filter's id.
export function useSaveFilterFollowingDefaults(mode: FilterMode) {
  const saveFilter = useSaveFilter();
  const { setDefault, viewsDefaultingTo } = useDefaultFilterCopies(mode);

  return async (filter: ListFilterModel, name: string, id?: string) => {
    // matched against the contents from before this save
    const views = id ? viewsDefaultingTo(filter, id) : [];

    const result = await saveFilter(filter, name, id);

    for (const view of views) {
      await setDefault(view, defaultCopyOfFilter(filter, id));
    }

    return result.data?.saveFilter.id;
  };
}
