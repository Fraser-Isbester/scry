// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

import { useRouter } from 'expo-router';
import type { ReactNode } from 'react';
import { KeyboardAvoidingView, Pressable, View } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { Txt } from './kit.tsx';
import { gutter, touch, useTheme } from './theme.ts';

/** Safe areas, keyboard and the header bar, once for every screen. */
export function Screen({
  title,
  back,
  right,
  children,
}: {
  title: ReactNode;
  back?: boolean;
  right?: ReactNode;
  children: ReactNode;
}) {
  const theme = useTheme();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  return (
    <KeyboardAvoidingView
      // Android draws edge to edge, so the window no longer resizes for the
      // keyboard and both platforms need the padding.
      behavior="padding"
      // The sides are for the notch in landscape, on every screen alike.
      style={{ flex: 1, backgroundColor: theme.bg, paddingLeft: insets.left, paddingRight: insets.right }}
    >
      <View style={{ paddingTop: insets.top, backgroundColor: theme.bg }}>
        <View
          style={{
            flexDirection: 'row',
            alignItems: 'center',
            minHeight: 52,
            paddingLeft: back ? 4 : gutter,
            paddingRight: 8,
            borderBottomWidth: 1,
            borderBottomColor: theme.line,
          }}
        >
          {back ? (
            <Pressable
              accessibilityRole="button"
              accessibilityLabel="Back"
              onPress={() => (router.canGoBack() ? router.back() : router.replace('/'))}
              style={({ pressed }) => ({
                minWidth: touch,
                minHeight: touch,
                alignItems: 'center',
                justifyContent: 'center',
                backgroundColor: pressed ? theme.pressed : undefined,
              })}
            >
              <Txt mono size={22} tone="steel">
                ‹
              </Txt>
            </Pressable>
          ) : null}
          <View style={{ flex: 1 }}>
            {typeof title === 'string' ? (
              <Txt accessibilityRole="header" bold size={17} tone="bright" numberOfLines={2}>
                {title}
              </Txt>
            ) : (
              title
            )}
          </View>
          {right}
        </View>
      </View>
      {children}
    </KeyboardAvoidingView>
  );
}
