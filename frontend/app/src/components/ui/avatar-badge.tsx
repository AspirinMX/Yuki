import { Image } from 'expo-image';
import { LinearGradient } from 'expo-linear-gradient';
import { StyleSheet, View } from 'react-native';
import { AppText as Text } from '@/components/ui/app-text';
import { useAppTheme } from '@/theme/theme-provider';
import { pickAvatarGradient } from '@/theme/tokens';

interface AvatarBadgeProps {
  name: string;
  seed?: string;
  imageUrl?: string | null;
  size?: number;
  online?: boolean;
  dotColor?: string;
}

export function AvatarBadge({
  name,
  seed,
  imageUrl,
  size = 48,
  online = false,
  dotColor = '#30D158',
}: AvatarBadgeProps) {
  const { palette } = useAppTheme();
  const initial = (name.trim().charAt(0) || 'D').toUpperCase();
  const gradient = pickAvatarGradient(seed || name || 'yuki');

  return (
    <View style={{ width: size, height: size }}>
      {imageUrl ? (
        <Image
          source={{ uri: imageUrl }}
          style={{ width: size, height: size, borderRadius: size / 2 }}
          contentFit="cover"
        />
      ) : (
        <LinearGradient
          colors={[gradient[0], gradient[1]]}
          start={{ x: 0, y: 0 }}
          end={{ x: 1, y: 1 }}
          style={[
            styles.circle,
            {
              width: size,
              height: size,
              borderRadius: size / 2,
            },
          ]}
        >
          <Text style={[styles.letter, { fontSize: Math.round(size * 0.42) }]}>{initial}</Text>
        </LinearGradient>
      )}
      {online ? (
        <View
          style={[
            styles.statusDot,
            {
              backgroundColor: dotColor,
              borderColor: palette.cardSurface,
              width: Math.max(11, Math.round(size * 0.24)),
              height: Math.max(11, Math.round(size * 0.24)),
              borderRadius: Math.max(6, Math.round(size * 0.12)),
            },
          ]}
        />
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  circle: {
    alignItems: 'center',
    justifyContent: 'center',
  },
  letter: {
    color: '#FFFFFF',
    fontWeight: '700',
  },
  statusDot: {
    position: 'absolute',
    right: 0,
    bottom: 0,
    borderWidth: 2,
  },
});
