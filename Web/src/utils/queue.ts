import { toQueueItem, type QueueTrackInput } from '../player/queue';

export function toPlayQueue(items: QueueTrackInput[]) {
  return items.map(toQueueItem);
}
