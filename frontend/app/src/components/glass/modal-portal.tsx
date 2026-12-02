import {
  createContext,
  Fragment,
  useContext,
  useMemo,
  useSyncExternalStore,
  type ReactNode,
} from 'react';
import { StyleSheet, View } from 'react-native';

interface PortalEntry {
  id: string;
  node: ReactNode;
}

interface PortalStore {
  mount: (id: string, node: ReactNode) => void;
  unmount: (id: string) => void;
  subscribe: (listener: () => void) => () => void;
  getSnapshot: () => readonly PortalEntry[];
}

function createPortalStore(): PortalStore {
  const entries = new Map<string, ReactNode>();
  const listeners = new Set<() => void>();
  let snapshot: readonly PortalEntry[] = [];

  const emit = () => {
    snapshot = Array.from(entries.entries()).map(([id, node]) => ({ id, node }));
    listeners.forEach((listener) => listener());
  };

  return {
    mount(id, node) {
      entries.set(id, node);
      emit();
    },
    unmount(id) {
      if (entries.delete(id)) {
        emit();
      }
    },
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    getSnapshot() {
      return snapshot;
    },
  };
}

const PortalContext = createContext<PortalStore | null>(null);

/**
 * 根级模态 Portal 宿主。
 *
 * 将 GlassModal 渲染在主 Activity 同一 Window 的最顶层，既能盖住底部悬浮导航岛，
 * 又避免 Android RN `<Modal>` 独立 Dialog 窗口收不到 WindowInsetsAnimationCompat
 * 输入法高度回调的问题。
 */
export function ModalPortalProvider({ children }: { children: ReactNode }) {
  const store = useMemo(() => createPortalStore(), []);

  return (
    <PortalContext.Provider value={store}>
      {children}
      <ModalPortalHost store={store} />
    </PortalContext.Provider>
  );
}

function ModalPortalHost({ store }: { store: PortalStore }) {
  const entries = useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);

  if (entries.length === 0) return null;

  return (
    <View style={styles.host} pointerEvents="box-none">
      {entries.map((entry) => (
        <Fragment key={entry.id}>{entry.node}</Fragment>
      ))}
    </View>
  );
}

export function useModalPortal(): PortalStore | null {
  return useContext(PortalContext);
}

const styles = StyleSheet.create({
  host: {
    position: 'absolute',
    top: 0,
    right: 0,
    bottom: 0,
    left: 0,
    zIndex: 1000,
    elevation: 1000,
  },
});
