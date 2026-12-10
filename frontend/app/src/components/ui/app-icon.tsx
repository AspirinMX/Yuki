import { Ionicons, MaterialCommunityIcons } from '@expo/vector-icons';
import { SymbolView, type SFSymbol } from 'expo-symbols';
import type { ComponentProps } from 'react';
import { Platform } from 'react-native';

type IoniconName = ComponentProps<typeof Ionicons>['name'];
type MCIName = ComponentProps<typeof MaterialCommunityIcons>['name'];

export type AppIconName =
  | 'chat'
  | 'chat-filled'
  | 'compass'
  | 'compass-filled'
  | 'person'
  | 'person-filled'
  | 'plus'
  | 'search'
  | 'back'
  | 'chevron-right'
  | 'send'
  | 'attach'
  | 'image'
  | 'camera'
  | 'document'
  | 'pin'
  | 'pin-filled'
  | 'clock'
  | 'clock-filled'
  | 'sparkles'
  | 'globe'
  | 'extension'
  | 'bell'
  | 'sun'
  | 'moon'
  | 'contrast'
  | 'trash'
  | 'edit'
  | 'check'
  | 'close'
  | 'stop'
  | 'refresh'
  | 'logout'
  | 'lock'
  | 'mail'
  | 'key'
  | 'brain'
  | 'more'
  | 'link'
  | 'reply'
  | 'copy'
  | 'chevron-down'
  | 'code'
  | 'phone'
  | 'trending'
  | 'flame'
  | 'game'
  | 'film'
  | 'planet'
  | 'desktop'
  | 'cafe'
  | 'wallet'
  | 'eye'
  | 'eye-off'
  | 'share'
  | 'keyboard'
  | 'expand'
  | 'contract'
  | 'pause'
  | 'hand';

type IconEntry =
  | { ion: IoniconName; sf: SFSymbol; mci?: never; rotate?: string }
  | { mci: MCIName; sf: SFSymbol; ion?: never; rotate?: string };

const ICON_MAP: Record<AppIconName, IconEntry> = {
  chat: { ion: 'chatbubble-ellipses-outline', sf: 'bubble.left.and.bubble.right' },
  'chat-filled': { ion: 'chatbubble-ellipses', sf: 'bubble.left.and.bubble.right.fill' },
  compass: { ion: 'compass-outline', sf: 'safari' },
  'compass-filled': { ion: 'compass', sf: 'safari.fill' },
  person: { ion: 'person-circle-outline', sf: 'person.crop.circle' },
  'person-filled': { ion: 'person-circle', sf: 'person.crop.circle.fill' },
  plus: { ion: 'add', sf: 'plus' },
  search: { ion: 'search', sf: 'magnifyingglass' },
  back: { ion: 'chevron-back', sf: 'chevron.left' },
  'chevron-right': { ion: 'chevron-forward', sf: 'chevron.right' },
  send: { ion: 'arrow-up', sf: 'arrow.up' },
  attach: { ion: 'add-circle-outline', sf: 'plus.circle' },
  image: { ion: 'image-outline', sf: 'photo' },
  camera: { ion: 'camera-outline', sf: 'camera' },
  document: { ion: 'document-text-outline', sf: 'doc.text' },
  pin: { mci: 'pin-outline', sf: 'pin', rotate: '45deg' },
  'pin-filled': { mci: 'pin', sf: 'pin.fill', rotate: '45deg' },
  clock: { ion: 'alarm-outline', sf: 'alarm' },
  'clock-filled': { ion: 'alarm', sf: 'alarm.fill' },
  sparkles: { ion: 'sparkles-outline', sf: 'sparkles' },
  globe: { ion: 'globe-outline', sf: 'globe' },
  extension: { ion: 'extension-puzzle-outline', sf: 'puzzlepiece.extension' },
  bell: { ion: 'notifications-outline', sf: 'bell' },
  sun: { ion: 'sunny-outline', sf: 'sun.max' },
  moon: { ion: 'moon-outline', sf: 'moon' },
  contrast: { ion: 'contrast-outline', sf: 'circle.lefthalf.filled' },
  trash: { ion: 'trash-outline', sf: 'trash' },
  edit: { ion: 'create-outline', sf: 'pencil' },
  check: { ion: 'checkmark', sf: 'checkmark' },
  close: { ion: 'close', sf: 'xmark' },
  stop: { ion: 'stop-circle', sf: 'stop.circle.fill' },
  refresh: { ion: 'refresh', sf: 'arrow.clockwise' },
  logout: { ion: 'log-out-outline', sf: 'rectangle.portrait.and.arrow.right' },
  lock: { ion: 'lock-closed-outline', sf: 'lock' },
  mail: { ion: 'mail-outline', sf: 'envelope' },
  key: { ion: 'key-outline', sf: 'key' },
  brain: { ion: 'bulb-outline', sf: 'brain.head.profile' },
  more: { ion: 'ellipsis-horizontal', sf: 'ellipsis' },
  link: { ion: 'link-outline', sf: 'link' },
  reply: { ion: 'arrow-undo-outline', sf: 'arrowshape.turn.up.left' },
  copy: { ion: 'copy-outline', sf: 'doc.on.doc' },
  'chevron-down': { ion: 'chevron-down', sf: 'chevron.down' },
  code: { ion: 'code-slash-outline', sf: 'chevron.left.forwardslash.chevron.right' },
  phone: { ion: 'phone-portrait-outline', sf: 'iphone' },
  trending: { ion: 'trending-up-outline', sf: 'chart.line.uptrend.xyaxis' },
  flame: { ion: 'flame-outline', sf: 'flame' },
  game: { ion: 'game-controller-outline', sf: 'gamecontroller' },
  film: { ion: 'film-outline', sf: 'film' },
  planet: { ion: 'planet-outline', sf: 'globe.asia.australia' },
  desktop: { ion: 'desktop-outline', sf: 'display' },
  cafe: { ion: 'cafe-outline', sf: 'cup.and.saucer' },
  wallet: { ion: 'wallet-outline', sf: 'creditcard' },
  eye: { ion: 'eye-outline', sf: 'eye' },
  'eye-off': { ion: 'eye-off-outline', sf: 'eye.slash' },
  share: { ion: 'share-outline', sf: 'square.and.arrow.up' },
  keyboard: { ion: 'keypad-outline', sf: 'keyboard' },
  expand: { ion: 'expand-outline', sf: 'arrow.up.left.and.arrow.down.right' },
  contract: { ion: 'contract-outline', sf: 'arrow.down.right.and.arrow.up.left' },
  pause: { ion: 'pause-circle-outline', sf: 'pause.circle' },
  hand: { ion: 'hand-left-outline', sf: 'hand.point.up.left' },
};

interface AppIconProps {
  name: AppIconName;
  size?: number;
  color: string;
}

export function AppIcon({ name, size = 20, color }: AppIconProps) {
  const entry = ICON_MAP[name];
  const rotateStyle = entry.rotate ? { transform: [{ rotate: entry.rotate }] } : undefined;
  const vectorIcon = entry.mci ? (
    <MaterialCommunityIcons name={entry.mci} size={size} color={color} style={rotateStyle} />
  ) : (
    <Ionicons name={entry.ion} size={size} color={color} style={rotateStyle} />
  );

  if (Platform.OS === 'ios') {
    return (
      <SymbolView
        name={entry.sf}
        size={size}
        tintColor={color}
        resizeMode="scaleAspectFit"
        fallback={vectorIcon}
      />
    );
  }
  return vectorIcon;
}
