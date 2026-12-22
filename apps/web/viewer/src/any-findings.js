import { jointNumber } from './any-engine.js';

/**
 * A comparison as sentences. They say how much something differs and how large
 * a difference has to be before it can be told from an error of measurement,
 * never that somebody did something wrong.
 */

/** The key of any-words.js for one difference: which way the learner is away from the example. */
export function differenceKey({ joint, measure, size, forward = 0, out = 0 }) {
  if (measure === 'height') return size > 0 ? 'diff.higher' : 'diff.lower';
  if (measure === 'bend') return size > 0 ? 'diff.bent' : 'diff.straight';
  if (measure === 'turn') return size > 0 ? 'diff.turnedLeft' : 'diff.turnedRight';
  if (Math.abs(forward) >= Math.abs(out)) return forward > 0 ? 'diff.forward' : 'diff.back';
  // Head and hips have no outer side; out is the left of the body for them.
  if (['head', 'nose', 'hips'].includes(joint)) return out > 0 ? 'diff.left' : 'diff.right';
  return out > 0 ? 'diff.outward' : 'diff.inward';
}

/** { text, limit } for one difference. */
export function differenceWords(speech, difference) {
  const angle = ['bend', 'turn'].includes(difference.measure), amount = value => angle ? speech.angle(Math.abs(value)) : speech.length(Math.abs(value));
  return { text: speech.say(differenceKey(difference), { joint: speech.joint(jointNumber(difference.joint)), size: amount(difference.size) }), limit: speech.say('diff.limit', { size: amount(difference.limit) }) };
}

/** One sentence for a part with another tempo, or for a moment at which one of the two waits. */
export function tempoWords(speech, { percent, wait }) {
  if (wait) return speech.say(wait > 0 ? 'tempo.longer' : 'tempo.shorter', { seconds: speech.seconds(Math.abs(wait) / 1000) });
  return speech.say(percent > 0 ? 'tempo.faster' : 'tempo.slower', { percent: speech.percent(Math.abs(percent)) });
}

/** When it happens, in the time of the learner. rate is the frames per second of that movement. */
export function timeWords(speech, { from, to }, matched, rate) {
  const [first, last] = [from, to].map(step => speech.seconds(matched[step][1] / rate));
  return first === last ? speech.say('time.at', { from: first }) : speech.say('time.span', { from: first, to: last });
}

/** Names of the joints of which not even half could be compared. */
export const unseenJoints = (speech, limits) => limits.filter(({ percent }) => percent < 50).map(({ joint }) => speech.joint(jointNumber(joint)));
