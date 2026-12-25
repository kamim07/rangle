import { jointNumber } from './motion-words.js';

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

/** One sentence for the pace that the learner keeps all along. */
export const paceWords = (speech, { percent }) => speech.say(percent > 0 ? 'tempo.allFaster' : 'tempo.allSlower', { percent: speech.percent(Math.abs(percent)) });

/**
 * One sentence for something that only one of the two does. rates are the frames per second of the example and of the learner.
 * about is there if only a stretch is certain: for how many milliseconds longer one of them goes on in it. Half a second is as exact as that is.
 */
export function onlyWords(speech, { example, frames, about }, rates) {
  if (about) return speech.say(example ? 'pair.aboutExample' : 'pair.aboutAttempt', { seconds: speech.seconds(Math.round(about / 500) / 2) });
  return speech.say(example ? 'pair.onlyExample' : 'pair.onlyAttempt', { seconds: speech.seconds(frames / rates[example ? 0 : 1]) });
}

/** When it happens, in the time of the learner. rate is the frames per second of that movement. */
export function timeWords(speech, { from, to }, matched, rate) {
  const [first, last] = [from, to].map(step => speech.seconds(matched[step][1] / rate));
  return first === last ? speech.say('time.at', { from: first }) : speech.say('time.span', { from: first, to: last });
}

/**
 * The joints that were compared for less than half of the time, in two lists.
 * hardly has those of arms and legs with their share of the time: whoever looks
 * for a difference there has to know that silence means nothing. ends are head,
 * hands and feet, which many detectors never report.
 */
export function unseenJoints(speech, limits) {
  const low = limits.filter(({ percent }) => percent < 50), isEnd = ({ joint }) => /head|nose|hand|heel|toe/.test(joint), name = ({ joint }) => speech.joint(jointNumber(joint));
  return { hardly: low.filter(one => !isEnd(one)).map(one => `${name(one)} (${speech.percent(one.percent)})`), ends: low.filter(isEnd).map(name) };
}
