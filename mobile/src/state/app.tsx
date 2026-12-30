// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import Constants from 'expo-constants';
import {
  createContext,
  type ReactNode,
  use,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';
import { AppState } from 'react-native';

import { httpClient, pair as pairRequest, type ScryClient } from '../api/client.ts';
import { ApiError, messageOf } from '../api/errors.ts';
import type { Access } from '../api/types.ts';
import type { ServerAddress } from '../pairing/address.ts';
import { clearCredentials, loadCredentials, saveCredentials } from './credentials';
import type { Credentials } from './credentials-shape.ts';
import { FleetFeed } from './fleet-feed.ts';
import { noticing401, transport } from './transport.ts';

export interface Paired {
  credentials: Credentials;
  client: ScryClient;
  feed: FleetFeed;
}

type State =
  | { phase: 'loading' }
  | { phase: 'unpaired'; notice: string | null }
  | { phase: 'paired'; paired: Paired };

interface App {
  state: State;
  /** Resolves with a warning to show, or null. Rejects when pairing failed. */
  pair(server: ServerAddress, code: string, name: string): Promise<string | null>;
  /** Forgets the server here even when it cannot be told. */
  unpair(): Promise<void>;
}

const AppContext = createContext<App | null>(null);

export const defaultDeviceName = Constants.deviceName ?? 'Phone';

export function AppProvider({ children }: { children: ReactNode }) {
  const [state, setState] = useState<State>({ phase: 'loading' });
  const current = useRef<Paired | null>(null);

  const leave = useCallback(async (notice: string | null) => {
    current.current?.feed.dispose();
    current.current = null;
    let problem = notice;
    try {
      await clearCredentials();
    } catch (err) {
      problem = [notice, `The key could not be erased from this phone: ${messageOf(err)}`].filter(Boolean).join(' ');
    }
    setState({ phase: 'unpaired', notice: problem });
  }, []);

  const enter = useCallback(
    (credentials: Credentials) => {
      current.current?.feed.dispose();
      const revoked = () => {
        // A late 401 of a pairing that was already replaced must not end the new one.
        if (current.current?.credentials.token !== credentials.token) return;
        void leave(`${credentials.host} no longer accepts this phone. Pair it again to go on.`);
      };
      const client = httpClient(credentials.baseUrl, credentials.token, noticing401(transport, revoked));
      const feed = new FleetFeed(client, revoked);
      const paired = { credentials, client, feed };
      current.current = paired;
      setState({ phase: 'paired', paired });
      if (AppState.currentState !== 'background') feed.resume();

      // Access can be changed on the server after pairing.
      client.device().then(
        (device) => {
          if (current.current !== paired) return;
          const updated = { ...paired, credentials: { ...credentials, device } };
          current.current = updated;
          setState({ phase: 'paired', paired: updated });
          // Only a cache of what the server just said, so a failure loses nothing.
          saveCredentials(updated.credentials).catch(() => {});
        },
        () => {
          // The feed reports the same trouble, where the person can see it.
        },
      );
    },
    [leave],
  );

  useEffect(() => {
    let cancelled = false;
    loadCredentials().then(
      (credentials) => {
        if (cancelled) return;
        if (credentials) enter(credentials);
        else setState({ phase: 'unpaired', notice: null });
      },
      (err) => {
        if (cancelled) return;
        setState({ phase: 'unpaired', notice: `The saved pairing could not be read: ${messageOf(err)}` });
      },
    );
    return () => {
      cancelled = true;
      current.current?.feed.dispose();
    };
  }, [enter]);

  useEffect(() => {
    // Not on 'inactive': iOS reports that while Face ID is on screen.
    const sub = AppState.addEventListener('change', (next) => {
      if (next === 'background') current.current?.feed.pause();
      if (next === 'active') current.current?.feed.resume();
    });
    return () => sub.remove();
  }, []);

  const app = useMemo<App>(
    () => ({
      state,
      pair: async (server, code, name) => {
        const { token, device } = await pairRequest(transport, server.baseUrl, code, name);
        const credentials = { ...server, token, device };
        try {
          await saveCredentials(credentials);
        } catch (err) {
          // A key that cannot be kept should not stay valid on the server.
          const undone = await httpClient(server.baseUrl, token, transport)
            .deleteDevice()
            .then(() => true, () => false);
          throw new Error(
            `This phone could not store its key: ${messageOf(err)}. ${
              undone ? 'The pairing was undone.' : `Remove "${name}" from the server's devices.`
            }`,
          );
        }
        const old = current.current;
        enter(credentials);
        if (old === null) return null;
        return old.client.deleteDevice().then(
          () => null,
          () => `${old.credentials.host} could not be told. Remove "${old.credentials.device.name}" there.`,
        );
      },
      unpair: async () => {
        const paired = current.current;
        if (paired === null) return;
        const { host, device } = paired.credentials;
        paired.feed.dispose();
        // Cleared first so that a 401 on the way does not run leave twice.
        current.current = null;
        const notice = await paired.client.deleteDevice().then(
          () => `Unpaired from ${host}.`,
          (err: unknown) =>
            err instanceof ApiError && err.status === 401
              ? `Unpaired. ${host} had already removed this phone.`
              : `This phone forgot its key, but ${host} could not be told (${messageOf(err)}). ` +
                `Until you remove "${device.name}" there, the server still lists it.`,
        );
        await leave(notice);
      },
    }),
    [state, enter, leave],
  );

  return <AppContext value={app}>{children}</AppContext>;
}

export function useApp(): App {
  const app = use(AppContext);
  if (app === null) throw new Error('useApp needs an AppProvider');
  return app;
}

/** For screens behind the pairing guard. */
export function usePaired(): Paired & { access: Access } {
  const { state } = useApp();
  const last = useRef<Paired | null>(null);
  if (state.phase === 'paired') last.current = state.paired;
  // A screen can render once more while the guard is taking it away.
  if (last.current === null) throw new Error('usePaired needs a paired phone');
  return { ...last.current, access: last.current.credentials.device.access };
}

export function useFeed() {
  const { feed } = usePaired();
  return useSyncExternalStore(feed.subscribe, feed.get, feed.get);
}
