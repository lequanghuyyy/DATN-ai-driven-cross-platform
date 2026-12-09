import { useEffect, useRef } from 'react';
import { CHANNEL_CHANGED, type ChannelChange } from '../../api/channel-changes';

export function useChannelChanges(channelId: string | undefined, refresh: (change: ChannelChange) => void) {
  const callback = useRef(refresh);
  callback.current = refresh;
  useEffect(() => {
    const handle = (event: Event) => {
      const change = (event as CustomEvent<ChannelChange>).detail;
      if (change?.channelId && (!channelId || change.channelId === channelId)) callback.current(change);
    };
    window.addEventListener(CHANNEL_CHANGED, handle);
    return () => window.removeEventListener(CHANNEL_CHANGED, handle);
  }, [channelId]);
}
