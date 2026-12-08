import { useMemo } from "react";
import { useFindSavedFilters } from "src/core/StashService";
import { SavedFilterDataFragment } from "src/core/generated-graphql";
import { ListFilterModel } from "src/models/list-filter/filter";

// fork: which saved filter the list is showing, for the toolbar's saved filter
// button to name. A saved filter is active when loading it would give the same
// search and criteria as now; loading one leaves the rest alone, so paging,
// sorting or resizing cards keeps the name.

function stable(o: Record<string, unknown>) {
  return Object.keys(o)
    .sort()
    .map((k) => [k, o[k]]);
}

export function criteriaKey(f: ListFilterModel) {
  return JSON.stringify({
    q: f.searchTerm ?? "",
    criteria: stable(f.makeSavedFilter()),
  });
}

// the key of a filter with no criteria and no search. A saved filter with
// nothing in it (a sort, from before saved filters stopped carrying one) is
// never the one showing: that's "No filter".
export const emptyCriteriaKey = (f: ListFilterModel) =>
  criteriaKey(f.clearCriteria(true));

// the key `filter` would have with this saved filter loaded into it, as the
// saved filter panel loads one; undefined if it won't parse
export function loadedCriteriaKey(
  filter: ListFilterModel,
  savedFilter: SavedFilterDataFragment
) {
  try {
    const loaded = filter.clone();
    loaded.applySavedCriteria(savedFilter);
    return criteriaKey(loaded);
  } catch {
    return undefined;
  }
}

export function useActiveSavedFilter(
  filter: ListFilterModel
): SavedFilterDataFragment | undefined {
  const { data } = useFindSavedFilters(filter.mode);
  const current = criteriaKey(filter);

  // biome-ignore lint/correctness/useExhaustiveDependencies: only redone when the key changes, so paging or zooming doesn't rebuild every saved filter
  return useMemo(() => {
    const saved = data?.findSavedFilters ?? [];
    if (saved.length === 0 || current === emptyCriteriaKey(filter)) {
      return undefined;
    }

    // a stored filter that won't parse just isn't the active one, and mustn't
    // take the toolbar down with it
    return saved.find((sf) => loadedCriteriaKey(filter, sf) === current);
  }, [data, current]);
}
