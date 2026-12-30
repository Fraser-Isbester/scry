// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { Stack } from 'expo-router';
import * as SplashScreen from 'expo-splash-screen';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';

import { AppProvider, useApp } from '../state/app.tsx';
import { useTheme } from '../ui/theme.ts';

SplashScreen.preventAutoHideAsync().catch(() => {});

export default function Layout() {
  return (
    <AppProvider>
      <StatusBar style="auto" />
      <Screens />
    </AppProvider>
  );
}

function Screens() {
  const { state } = useApp();
  const theme = useTheme();
  const ready = state.phase !== 'loading';

  useEffect(() => {
    if (ready) SplashScreen.hideAsync().catch(() => {});
  }, [ready]);

  // The splash stays up until the keychain has answered, so the pairing screen
  // never flashes at someone who is already paired.
  if (!ready) return null;
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: theme.bg } }}>
      <Stack.Protected guard={state.phase === 'paired'}>
        <Stack.Screen name="index" />
        <Stack.Screen name="session/[id]" />
        <Stack.Screen name="new" />
        <Stack.Screen name="settings" />
      </Stack.Protected>
      <Stack.Screen name="pair" />
    </Stack>
  );
}
