import localForage from "localforage";
import isEqual from "lodash-es/isEqual";
import React, {
  Dispatch,
  SetStateAction,
  useCallback, // fork
  useEffect,
} from "react";
import { View } from "src/components/List/views";
import { ConfigImageLightboxInput } from "src/core/generated-graphql";

interface IInterfaceQueryConfig {
  filter: string;
  itemsPerPage: number;
  currentPage: number;
}

export interface IViewConfig {
  showSidebar?: boolean;
}

type IQueryConfig = Record<string, IInterfaceQueryConfig>;

interface IInterfaceConfig {
  queryConfig: IQueryConfig;
  imageLightbox: ConfigImageLightboxInput;
  // Partial is required because using View makes the key mandatory
  viewConfig: Partial<Record<View, IViewConfig>>;
}

export interface IChangelogConfig {
  versions: Record<string, boolean>;
}

interface ILocalForage<T> {
  data?: T;
  error: Error | null;
  loading: boolean;
}

const Loading: Record<string, boolean> = {};
const Cache: Record<string, object> = {};

// fork: every instance of a key shows the one cached value. Each used to keep
// its own and write it back on its next render, undoing the others' changes
const Instances: Record<string, Set<() => void>> = {};
function notify(key: string) {
  for (const update of Instances[key] ?? []) update();
}

export function useLocalForage<T extends {}>(
  key: string,
  defaultValue: T = {} as T
): [ILocalForage<T>, Dispatch<SetStateAction<T>>] {
  const [error, setError] = React.useState<Error | null>(null);
  const [data, setData] = React.useState<T>(Cache[key] as T);
  const [loading, setLoading] = React.useState(Loading[key]);

  useEffect(() => {
    async function runAsync() {
      try {
        let parsed = await localForage.getItem<T>(key);
        if (typeof parsed === "string") {
          parsed = JSON.parse(parsed ?? "null");
        }
        if (parsed !== null) {
          setData(parsed);
          Cache[key] = parsed;
        } else {
          setData(defaultValue);
          Cache[key] = defaultValue;
        }
        setError(null);
      } catch (err) {
        if (err instanceof Error) setError(err);
        Cache[key] = defaultValue;
      } finally {
        Loading[key] = false;
        setLoading(false);
        notify(key); // fork
      }
    }

    if (!loading && !Cache[key]) {
      Loading[key] = true;
      setLoading(true);
      runAsync();
    }
  }, [loading, key, defaultValue]);

  // fork
  useEffect(() => {
    const update = () => {
      setData(Cache[key] as T);
      setLoading(Loading[key]);
    };
    Instances[key] ??= new Set();
    const instances = Instances[key];
    instances.add(update);
    // it may have changed between rendering and now
    if (Cache[key]) update();
    return () => {
      instances.delete(update);
    };
  }, [key]);

  // fork: a change starts from the cached value, not this instance's
  const set = useCallback<Dispatch<SetStateAction<T>>>(
    (value) => {
      const prev = Cache[key] as T;
      const next = value instanceof Function ? value(prev) : value;
      if (isEqual(prev, next)) return;
      Cache[key] = { ...prev, ...next };
      localForage.setItem(key, Cache[key]);
      notify(key);
    },
    [key]
  );

  const isLoading = loading || loading === undefined;

  return [{ data, error, loading: isLoading }, set]; // fork
}

export const useInterfaceLocalForage = () =>
  useLocalForage<IInterfaceConfig>("interface");

export const useChangelogStorage = () =>
  useLocalForage<IChangelogConfig>("changelog");
