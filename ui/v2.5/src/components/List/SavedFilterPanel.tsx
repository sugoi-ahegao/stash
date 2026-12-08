import React, { useRef, useState } from "react";
import {
  Button,
  ButtonGroup,
  Dropdown,
  FormControl,
  Overlay,
  Popover,
} from "react-bootstrap";
import { FormattedMessage, useIntl } from "react-intl";
import { IconDefinition } from "@fortawesome/fontawesome-svg-core";
import {
  faBookmark,
  faCheck,
  faEllipsis,
  faPen,
  faPlus,
  faRotateLeft,
  faSave,
  faStar,
  faTimes,
  faTrash,
} from "@fortawesome/free-solid-svg-icons";
import {
  faBookmark as faBookmarkOutline,
  faStar as faStarOutline,
} from "@fortawesome/free-regular-svg-icons";
import cx from "classnames";
import {
  useFindSavedFilters,
  useRenameSavedFilter,
  useSavedFilterDestroy,
} from "src/core/StashService";
import { SavedFilterDataFragment } from "src/core/generated-graphql";
import { useToast } from "src/hooks/Toast";
import { ListFilterModel } from "src/models/list-filter/filter";
import { Icon } from "../Shared/Icon";
import { LoadingIndicator } from "../Shared/LoadingIndicator";
import {
  criteriaKey,
  loadedCriteriaKey,
  useActiveSavedFilter,
} from "./activeSavedFilter";
import {
  defaultCopyOfFilter,
  defaultCopyOfSaved,
  savedFilterOfDefault,
  useDefaultFilterCopies,
  useSaveFilterFollowingDefaults,
} from "./savedFilterDefault";
import { ISavedFilterLoaded, notifySavedFilterLoaded } from "./SavedFilterList";
import { View } from "./views";

// fork: the saved filters of a list, the same in the toolbar's popover and the
// sidebar's section, headed as the display options are (DisplayOptions.tsx). Every
// operation is on its row and happens in place: no menus or modals, which would
// close the popover underneath.

interface ISavedFilterPanelProps {
  filter: ListFilterModel;
  onSetFilter: (f: ListFilterModel) => void;
  view?: View;
  source: ISavedFilterLoaded["source"];
  // called after a filter is loaded, for the popover to close itself
  onLoaded?: () => void;
}

// what the panel is part way through; one thing at a time
type Pending =
  // naming a new saved filter, from the current filters or the unsaved default
  | { kind: "new"; fromDefault: boolean; clash?: SavedFilterDataFragment }
  // "menu" is a row's rename and delete, open under it
  | { kind: "delete" | "rename"; id: string };

const IconButton: React.FC<{
  icon: IconDefinition;
  label: string;
  onClick: () => void;
  disabled?: boolean;
  className?: string;
  expanded?: boolean;
}> = ({ icon, label, onClick, disabled, className, expanded }) => (
  <button
    type="button"
    className={cx("saved-filter-icon", className)}
    title={label}
    aria-label={label}
    aria-expanded={expanded}
    onClick={onClick}
    disabled={disabled}
  >
    <Icon icon={icon} />
  </button>
);

// the ⋯ button, as a Dropdown toggle (it passes onClick and aria props)
const MoreToggle = React.forwardRef<
  HTMLButtonElement,
  React.ComponentPropsWithoutRef<"button"> & { label: string }
>(({ label, className, children: _children, ...props }, ref) => (
  <button
    ref={ref}
    type="button"
    className={cx("saved-filter-icon", className)}
    title={label}
    aria-label={label}
    {...props}
  >
    <Icon icon={faEllipsis} />
  </button>
));
MoreToggle.displayName = "MoreToggle";

const NameInput: React.FC<{
  initial?: string;
  submitLabel: string;
  submitIcon: IconDefinition;
  onSubmit: (name: string) => void;
  onCancel: () => void;
  disabled: boolean;
}> = ({
  initial = "",
  submitLabel,
  submitIcon,
  onSubmit,
  onCancel,
  disabled,
}) => {
  const intl = useIntl();
  const [name, setName] = useState(initial);
  // the backend trims the name and rejects an empty one
  const trimmed = name.trim();

  function submit() {
    if (trimmed && !disabled) onSubmit(trimmed);
  }

  return (
    <div className="saved-filter-row">
      <FormControl
        className="saved-filter-field saved-filter-name"
        size="sm"
        autoFocus
        value={name}
        placeholder={`${intl.formatMessage({ id: "filter_name" })}…`}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e: React.KeyboardEvent<HTMLInputElement>) => {
          if (e.key === "Enter") {
            e.preventDefault();
            submit();
          } else if (e.key === "Escape") {
            // an enclosing popover closes on escape's keyup (useRootClose), so
            // stop it there, and abandon on keyup while this input still exists
            e.preventDefault();
            e.stopPropagation();
          }
        }}
        onKeyUp={(e: React.KeyboardEvent<HTMLInputElement>) => {
          if (e.key === "Escape") {
            e.stopPropagation();
            // the input goes, and focus would fall out of the panel with it
            e.currentTarget
              .closest<HTMLElement>(".saved-filter-panel")
              ?.focus();
            onCancel();
          }
        }}
      />
      <IconButton
        icon={submitIcon}
        label={submitLabel}
        onClick={submit}
        disabled={disabled || !trimmed}
      />
      <IconButton
        icon={faTimes}
        label={intl.formatMessage({ id: "actions.cancel" })}
        onClick={onCancel}
      />
    </div>
  );
};

const Confirm: React.FC<{
  text: React.ReactNode;
  action: React.ReactNode;
  variant: "primary" | "danger";
  onConfirm: () => void;
  onCancel: () => void;
  disabled: boolean;
}> = ({ text, action, variant, onConfirm, onCancel, disabled }) => {
  const intl = useIntl();

  return (
    <div className="saved-filter-row saved-filter-confirm">
      <span className="saved-filter-question">{text}</span>
      <Button
        size="sm"
        variant={variant}
        onClick={onConfirm}
        disabled={disabled}
      >
        {action}
      </Button>
      <IconButton
        icon={faTimes}
        label={intl.formatMessage({ id: "actions.cancel" })}
        onClick={onCancel}
      />
    </div>
  );
};

export const SavedFilterPanel: React.FC<ISavedFilterPanelProps> = ({
  filter,
  onSetFilter,
  view,
  source,
  onLoaded,
}) => {
  const intl = useIntl();
  const Toast = useToast();

  const { data, error } = useFindSavedFilters(filter.mode);
  const savedFilters = data?.findSavedFilters ?? [];

  // the saved filter whose criteria and search are exactly what's set, if any
  const showing = useActiveSavedFilter(filter);
  const { copies, setDefault, viewsDefaultingTo } = useDefaultFilterCopies(
    filter.mode
  );
  const saveFilter = useSaveFilterFollowingDefaults(filter.mode);
  const renameFilter = useRenameSavedFilter();
  const [destroyFilter] = useSavedFilterDestroy();

  const [search, setSearch] = useState("");
  const [pending, setPending] = useState<Pending>();
  const [busy, setBusy] = useState(false);

  const copy = (view && copies[view]) || undefined;
  // until the saved filters arrive there's no telling whether it's unsaved
  const defaultSaved =
    copy && data ? savedFilterOfDefault(filter, copy, savedFilters) : undefined;
  const unsavedDefault = data && copy && !defaultSaved ? copy : undefined;
  const currentIsDefault =
    !!copy && loadedCriteriaKey(filter, copy) === criteriaKey(filter);

  const label = (id: string) => intl.formatMessage({ id });
  const panelLabel = (id: string) => label(`saved_filter_panel.${id}`);
  const cancel = () => setPending(undefined);

  // resolves false if it failed, leaving whatever was being typed in place
  async function run(operation: () => Promise<unknown>, done?: string) {
    try {
      setBusy(true);
      await operation();
      if (done) Toast.success(done);
      return true;
    } catch (err) {
      Toast.error(err);
      return false;
    } finally {
      setBusy(false);
    }
  }

  const savedToast = () =>
    intl.formatMessage(
      { id: "toast.saved_entity" },
      { entity: label("filter").toLocaleLowerCase() }
    );

  function load(f: SavedFilterDataFragment) {
    const loaded = filter.clone();
    loaded.applySavedCriteria(f);
    onSetFilter(loaded);
    return loaded;
  }

  // back to nothing set (criteria and search; sort and view stay, as when
  // loading a saved filter)
  function loadAll() {
    const cleared = filter.clone();
    cleared.criteria = [];
    cleared.searchTerm = "";
    cleared.currentPage = 1;
    onSetFilter(cleared);
    onLoaded?.();
  }

  function loadSaved(f: SavedFilterDataFragment) {
    const loaded = load(f);
    notifySavedFilterLoaded({
      filter: loaded,
      savedFilter: f,
      source,
      view,
    });
    onLoaded?.();
  }

  // saves the current filters, or the unsaved default, which then follows the
  // saved filter made from it
  async function save(name: string, fromDefault: boolean, id?: string) {
    const ok = await run(async () => {
      if (!fromDefault) {
        await saveFilter(filter, name, id);
      } else if (view && unsavedDefault) {
        const model = filter.clone();
        model.configureFromSavedFilter(unsavedDefault);
        model.searchTerm = unsavedDefault.find_filter?.q ?? "";
        const savedID = await saveFilter(model, name, id);
        await setDefault(view, defaultCopyOfFilter(model, savedID));
      }
    }, savedToast());
    if (ok) cancel();
  }

  function submitNew(name: string, fromDefault: boolean) {
    const clash = savedFilters.find(
      (f) => f.name.toLowerCase() === name.toLowerCase()
    );
    if (clash) setPending({ kind: "new", fromDefault, clash });
    else save(name, fromDefault);
  }

  async function rename(f: SavedFilterDataFragment, name: string) {
    if (name === f.name) {
      cancel();
      return;
    }

    // saved filter names are unique per mode. The unique index is
    // case-sensitive, but saving matches names case-insensitively, so do the
    // same here rather than allowing a confusing "foo"/"Foo" pair.
    const existing = savedFilters.find(
      (o) => o.id !== f.id && o.name.toLowerCase() === name.toLowerCase()
    );
    if (existing) {
      Toast.error(
        intl.formatMessage(
          { id: "toast.filter_name_exists" },
          { entityName: existing.name }
        )
      );
      return;
    }

    if (await run(() => renameFilter(f, name), savedToast())) cancel();
  }

  async function remove(f: SavedFilterDataFragment) {
    const views = viewsDefaultingTo(filter, f.id);
    const ok = await run(
      async () => {
        await destroyFilter({ variables: { input: { id: f.id } } });
        for (const v of views) await setDefault(v, null);
      },
      intl.formatMessage(
        { id: "toast.delete_past_tense" },
        {
          count: 1,
          singularEntity: label("filter"),
          pluralEntity: label("filters"),
        }
      )
    );
    if (ok) cancel();
  }

  function renderNew(
    p: Extract<Pending, { kind: "new" }>,
    fromDefault: boolean
  ) {
    const { clash } = p;
    if (clash) {
      return (
        <Confirm
          text={
            <FormattedMessage
              id={
                fromDefault
                  ? "saved_filter_panel.replace_with_default_confirm"
                  : "saved_filter_panel.replace_confirm"
              }
              values={{ name: clash.name }}
            />
          }
          action={panelLabel("replace")}
          variant="primary"
          onConfirm={() => save(clash.name, fromDefault, clash.id)}
          onCancel={cancel}
          disabled={busy}
        />
      );
    }

    return (
      <NameInput
        submitIcon={faSave}
        submitLabel={label("actions.save")}
        onSubmit={(name) => submitNew(name, fromDefault)}
        onCancel={cancel}
        disabled={busy}
      />
    );
  }

  // one row's star is always filled: the page's default, No filter's when
  // none is set. An empty star moves the default to its row; a filled one
  // clears it, back to No filter, except No filter's own, which is that already.
  function renderStar(
    isDefault: boolean,
    makeDefault: () => Promise<unknown>,
    isNoFilter = false
  ) {
    if (!view) return;
    let onClick: (() => Promise<unknown>) | undefined = makeDefault;
    if (isDefault) {
      onClick = isNoFilter ? undefined : () => setDefault(view, null);
    }

    let labelID = "make_default";
    if (isDefault) labelID = isNoFilter ? "is_default" : "clear_default";

    return (
      <IconButton
        icon={isDefault ? faStar : faStarOutline}
        className={cx({ "is-default": isDefault })}
        label={panelLabel(labelID)}
        onClick={() => {
          if (onClick) run(onClick);
        }}
        disabled={busy}
      />
    );
  }

  // always first, filled when nothing is set
  function renderNoFilter() {
    const empty = !filter.criteria.length && !filter.searchTerm;
    const isShowing =
      empty && !showing && !(unsavedDefault && currentIsDefault);

    return (
      <li>
        <div className={cx("saved-filter-row", { showing: isShowing })}>
          <span className="saved-filter-lead" />
          <button
            type="button"
            className="saved-filter-name"
            aria-current={isShowing || undefined}
            onClick={loadAll}
          >
            <span>{panelLabel("no_filter")}</span>
          </button>
          {renderStar(!copy, () => setDefault(view!, null), true)}
        </div>
      </li>
    );
  }

  function renderUnsavedDefault(unsaved: SavedFilterDataFragment) {
    if (!view) return;
    if (pending?.kind === "new" && pending.fromDefault) {
      return <li>{renderNew(pending, true)}</li>;
    }

    const isShowing = currentIsDefault && !showing;

    return (
      <li className="saved-filter-unsaved">
        <div className={cx("saved-filter-row", { showing: isShowing })}>
          <span className="saved-filter-lead" />
          <button
            type="button"
            className="saved-filter-name"
            aria-current={isShowing || undefined}
            onClick={() => {
              load(unsaved);
              onLoaded?.();
            }}
          >
            <span>{panelLabel("unsaved_default")}</span>
          </button>
          {renderStar(true, async () => {})}
          <IconButton
            icon={faPlus}
            label={panelLabel("save_as")}
            onClick={() => setPending({ kind: "new", fromDefault: true })}
            disabled={busy}
          />
          <IconButton
            icon={faRotateLeft}
            label={panelLabel("reset_default")}
            onClick={() => run(() => setDefault(view, null))}
            disabled={busy}
          />
        </div>
      </li>
    );
  }

  function renderRow(f: SavedFilterDataFragment) {
    const isDefault = defaultSaved?.id === f.id;
    const mine =
      pending && pending.kind !== "new" && pending.id === f.id
        ? pending
        : undefined;

    if (mine?.kind === "rename") {
      return (
        <NameInput
          initial={f.name}
          submitIcon={faCheck}
          submitLabel={label("actions.rename")}
          onSubmit={(name) => rename(f, name)}
          onCancel={cancel}
          disabled={busy}
        />
      );
    }

    if (mine?.kind === "delete") {
      const isADefault = viewsDefaultingTo(filter, f.id).length > 0;

      return (
        <Confirm
          text={
            <>
              <FormattedMessage
                id="saved_filter_panel.delete_confirm"
                values={{ name: f.name }}
              />
              {isADefault && (
                <>
                  {" "}
                  <FormattedMessage id="saved_filter_panel.delete_default_note" />
                </>
              )}
            </>
          }
          action={label("actions.delete")}
          variant="danger"
          onConfirm={() => remove(f)}
          onCancel={cancel}
          disabled={busy}
        />
      );
    }

    const isShowing = showing?.id === f.id;

    return (
      <div className={cx("saved-filter-row", { showing: isShowing })}>
        <IconButton
          // filled red, as the toolbar's, when it's what's set
          icon={isShowing ? faBookmark : faBookmarkOutline}
          className={cx("saved-filter-lead", { "is-applied": isShowing })}
          label={panelLabel("replace_with_current")}
          // one tap: overwriting is what the button is for (the toast says so)
          onClick={() =>
            run(() => saveFilter(filter, f.name, f.id), savedToast())
          }
          disabled={busy}
        />
        <button
          type="button"
          className="saved-filter-name"
          aria-current={isShowing || undefined}
          title={f.name}
          onClick={() => loadSaved(f)}
        >
          <span>{f.name}</span>
        </button>
        {renderStar(isDefault, () => setDefault(view!, defaultCopyOfSaved(f)))}
        {/* a menu that pops up, as upstream's did. Fixed, so the scrolling
            list doesn't clip it; not portalled, so choosing from it doesn't
            count as a click outside the toolbar's popover */}
        <Dropdown className="saved-filter-more">
          <Dropdown.Toggle
            as={MoreToggle}
            id={`saved-filter-more-${f.id}`}
            label={panelLabel("more")}
            disabled={busy}
          />
          <Dropdown.Menu
            align="right"
            className="saved-filter-more-menu"
            popperConfig={{ strategy: "fixed" }}
          >
            <Dropdown.Item
              as="button"
              onClick={() => setPending({ kind: "rename", id: f.id })}
            >
              <Icon icon={faPen} />
              <span>{label("actions.rename")}</span>
            </Dropdown.Item>
            <Dropdown.Item
              as="button"
              className="text-danger"
              onClick={() => setPending({ kind: "delete", id: f.id })}
            >
              <Icon icon={faTrash} />
              <span>{label("actions.delete")}</span>
            </Dropdown.Item>
          </Dropdown.Menu>
        </Dropdown>
      </div>
    );
  }

  function renderList() {
    if (error) return <h6 className="text-center">{error.message}</h6>;
    if (!data) return <LoadingIndicator message="" />;

    const needle = search.toLowerCase();
    const found = savedFilters.filter((f) =>
      f.name.toLowerCase().includes(needle)
    );
    return (
      <ul className="saved-filter-rows">
        {renderNoFilter()}
        {unsavedDefault && renderUnsavedDefault(unsavedDefault)}
        {found.map((f) => (
          <li key={f.id}>{renderRow(f)}</li>
        ))}
      </ul>
    );
  }

  return (
    <div className="saved-filter-panel" tabIndex={-1}>
      <section>
        {/* the sidebar's section is already headed so */}
        {source === "toolbar" && (
          <h6>{label("search_filter.saved_filters")}</h6>
        )}
        <FormControl
          className="saved-filter-field"
          size="sm"
          placeholder={panelLabel("find")}
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        {renderList()}
        {pending?.kind === "new" && !pending.fromDefault ? (
          renderNew(pending, false)
        ) : (
          // the last row: save what's showing as a new saved filter
          <div className="saved-filter-row saved-filter-add">
            <button
              type="button"
              className="saved-filter-name"
              onClick={() => setPending({ kind: "new", fromDefault: false })}
              disabled={busy}
            >
              <span className="saved-filter-add-icon">
                <Icon icon={faPlus} />
              </span>
              <span>{panelLabel("save_current")}</span>
            </button>
          </div>
        )}
      </section>
    </div>
  );
};

export const SavedFilterPanelDropdown: React.FC<
  Omit<ISavedFilterPanelProps, "source" | "onLoaded"> & {
    menuPortalTarget?: Element | DocumentFragment;
    toggleLabel?: React.ReactNode;
    toggleCaret?: React.ReactNode;
    toggleClassName?: string;
  }
> = ({
  menuPortalTarget,
  toggleLabel,
  toggleCaret,
  toggleClassName,
  ...props
}) => {
  const intl = useIntl();
  const target = useRef<HTMLButtonElement>(null);
  const [show, setShow] = useState(false);

  const title = intl.formatMessage({ id: "search_filter.saved_filters" });

  return (
    <ButtonGroup className="saved-filter-dropdown">
      <Button
        ref={target}
        variant="secondary"
        className={cx(toggleClassName, { active: show })}
        title={title}
        aria-expanded={show}
        onClick={() => setShow(!show)}
      >
        <Icon icon={faBookmark} />
        {toggleLabel}
        {toggleCaret}
      </Button>
      {/* the display options' popover; the panel mounts afresh each time */}
      <Overlay
        target={target.current}
        container={menuPortalTarget as HTMLElement | undefined}
        show={show}
        placement="bottom"
        rootClose
        onHide={() => setShow(false)}
      >
        <Popover
          id="saved-filter-popover"
          className="display-options saved-filter-popover"
        >
          <Popover.Content>
            <SavedFilterPanel
              {...props}
              source="toolbar"
              onLoaded={() => setShow(false)}
            />
          </Popover.Content>
        </Popover>
      </Overlay>
    </ButtonGroup>
  );
};
