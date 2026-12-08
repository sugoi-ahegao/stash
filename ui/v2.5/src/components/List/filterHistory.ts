import { useCallback, useEffect, useRef } from "react";
import { useHistory, useLocation } from "react-router-dom";
import { isEqual } from "lodash-es";
import { ListFilterModel } from "src/models/list-filter/filter";
import { SortDirectionEnum } from "src/core/generated-graphql";
import { DisplayMode } from "src/models/list-filter/types";

type Location = ReturnType<typeof useLocation>;

// fork: Back undoes changes made to a list. Criteria, search, page, sort and view
// each add a history entry; card size and page size replace the current one, and
// Back leaves them alone.
// docs/decisions/0016-back-undoes-list-changes.md

// what this device remembers of a list's sort and view while an entry shows.
// Back and Forward put it back, so undoing a sort a link supplied doesn't make
// that link's sort the remembered one.
export interface ILook {
  sortBy?: string;
  sortDirection?: SortDirectionEnum;
  displayMode?: DisplayMode;
}

export interface ILookChange {
  before: ILook;
  after: ILook;
}

export interface IHistoryOptions {
  // a change nobody made, which Back mustn't stop at
  replace?: boolean;
  look?: ILookChange;
}

interface IListState {
  // shared by the entries one list made by filtering, from one starting entry
  listVisit?: number;
  // their order, from the starting entry's 0
  step?: number;
  // the entry holding the edit under way (a search being typed, a slider)
  editEntry?: number;
  look?: ILook;
  // on a detail page, the entries behind this tab that are the same page's
  tabDepth?: number;
}

const listState = (location: Location | undefined) =>
  (location?.state ?? {}) as IListState;

const newID = () => Math.floor(Math.random() * 10 ** 9);

function whatChanged(from: ListFilterModel, to: ListFilterModel) {
  const criteria = !isEqual(from.getEncodedParams().c, to.getEncodedParams().c);
  const search = from.searchTerm !== to.searchTerm;
  const sort =
    from.sortBy !== to.sortBy ||
    from.sortDirection !== to.sortDirection ||
    from.randomSeed !== to.randomSeed;
  const view = from.displayMode !== to.displayMode;
  // a new page size goes back to page 1: that isn't a page change
  const page =
    from.currentPage !== to.currentPage &&
    from.itemsPerPage === to.itemsPerPage;
  return {
    searchOnly: search && !criteria && !sort && !view,
    criteriaOnly: criteria && !search && !sort && !view,
    step: criteria || search || sort || view || page,
  };
}

// One edit is one entry, however often it pauses long enough to apply: a
// search from the field's first change until it loses focus, a slider for as
// long as nothing else changes.
interface IEdit {
  id: number;
  by: HTMLInputElement | string;
  // the search and criteria from before it
  started: ListFilterModel;
}

let settling: string | undefined;

// the next change is part of an edit that settles into one entry, `key`
// naming the control (a filter's slider)
export function settleEdit(key: string) {
  settling = key;
}

const backToStart = (edit: IEdit, to: ListFilterModel) =>
  edit.started.searchTerm === to.searchTerm &&
  isEqual(edit.started.getEncodedParams().c, to.getEncodedParams().c);

export function useFilterHistory() {
  const history = useHistory();
  const editing = useRef<IEdit>();

  return useCallback(
    (from: ListFilterModel, to: ListFilterModel, opts?: IHistoryOptions) => {
      const settle = settling;
      settling = undefined;

      const search = to.makeQueryParameters();
      const { step, searchOnly, criteriaOnly } = whatChanged(from, to);
      const { look } = opts ?? {};
      const state = () =>
        look
          ? { ...listState(history.location), look: look.after }
          : history.location.state;

      // paging in the lightbox is looking through images, not through results:
      // Back there closes it
      if (opts?.replace || !step || document.querySelector(".Lightbox")) {
        history.replace({ ...history.location, search, state: state() });
        return;
      }

      let by: IEdit["by"] | undefined;
      if (searchOnly && document.activeElement instanceof HTMLInputElement) {
        by = document.activeElement;
      } else if (criteriaOnly && settle) {
        by = settle;
      }

      const current = editing.current;
      if (
        current &&
        by !== undefined &&
        current.by === by &&
        current.id === listState(history.location).editEntry
      ) {
        if (backToStart(current, to)) {
          // undone again: drop the entry rather than leave a Back that does
          // nothing
          editing.current = undefined;
          history.goBack();
        } else {
          history.replace({ ...history.location, search, state: state() });
        }
        return;
      }

      let { listVisit } = listState(history.location);
      if (listVisit === undefined) {
        listVisit = newID();
        history.replace({
          ...history.location,
          state: {
            ...listState(history.location),
            listVisit,
            step: 0,
            look: look?.before,
          },
        });
      }

      let editEntry: number | undefined;
      editing.current = undefined;
      if (by !== undefined) {
        editEntry = newID();
        const started = { id: editEntry, by, started: from };
        editing.current = started;
        if (by instanceof HTMLInputElement) {
          by.addEventListener(
            "blur",
            () => {
              if (editing.current === started) editing.current = undefined;
            },
            { once: true }
          );
        }
      }

      history.push({
        ...history.location,
        search,
        state: {
          ...listState(history.location),
          listVisit,
          step: (listState(history.location).step ?? 0) + 1,
          editEntry,
          look: look?.after,
        },
      });
    },
    [history]
  );
}

// the look an entry was showing with, if it recorded one
export const entryLook = (location: Location) => listState(location).look;

// a dialog over the list, which Back or Forward closes: the list under it
// changes, and the dialog would otherwise put its older filter back
export function useClosedByBack(
  showModal: (content: React.ReactNode) => void,
  closeModal: () => void
) {
  const history = useHistory();
  const open = useRef(false);

  useEffect(
    () =>
      history.listen((_, action) => {
        if (action === "POP" && open.current) {
          open.current = false;
          closeModal();
        }
      }),
    [history, closeModal]
  );

  return {
    showModal: useCallback(
      (content: React.ReactNode) => {
        open.current = true;
        showModal(content);
      },
      [showModal]
    ),
    closeModal: useCallback(() => {
      open.current = false;
      closeModal();
    }, [closeModal]),
  };
}

// Back or Forward between two entries of one list's filtering: how many
// entries it moved (negative is back), or 0 for any other navigation
export function steppedWithinList(
  action: string,
  from: Location | undefined,
  to: Location
) {
  const { listVisit, step = 0 } = listState(to);
  if (action !== "POP" || listVisit === undefined) return 0;
  if (listVisit !== listState(from).listVisit) return 0;
  return step - (listState(from).step ?? 0);
}

// an earlier entry's URL names the card and page size it had then: keep the
// present ones
function keepSizes(from: ListFilterModel, to: ListFilterModel) {
  to.zoomIndex = from.zoomIndex;
  to.itemsPerPage = from.itemsPerPage;
}

// the filter an earlier entry brings back
export function entryFilter(shown: ListFilterModel, search: string) {
  const entry = shown.empty();
  entry.configureFromQueryString(search);
  keepSizes(shown, entry);
  return entry;
}

// whether an entry would show what's already shown: a new page size goes back to
// page 1 in place, which can leave an entry the same as the one before it
export function showsSameResults(
  shown: ListFilterModel,
  entry: ListFilterModel
) {
  return !whatChanged(shown, entry).step;
}

// the entries behind this one that are the same detail page's
const entriesBehind = (location: Location) => {
  const { tabDepth = 0, step = 0 } = listState(location);
  return tabDepth + step;
};

// a detail page's tab switch is an entry too, so Back returns to the tab left,
// filtered as it was
export function pushTab(history: ReturnType<typeof useHistory>, path: string) {
  history.push(path, { tabDepth: entriesBehind(history.location) + 1 });
}

// goBackOrReplace from a detail page whose item is gone: past every entry of
// its own, not only the last
export function leaveDetailPage(
  history: ReturnType<typeof useHistory>,
  defaultPath: string
) {
  const own = entriesBehind(history.location) + 1;
  if (history.length > own) history.go(-own);
  else history.replace(defaultPath);
}
