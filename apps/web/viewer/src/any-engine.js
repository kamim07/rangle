import { Engine, ENGINE_REASONS, EngineError } from './engine.js';
import { JOINT_NAMES } from './motion-words.js';

/**
 * The solver as this page needs it. All that depends on how the solver spells
 * its options and answers is in this file.
 */

/** Longest time for one calculation, in milliseconds. What fits together takes seconds. */
const PATIENCE = 240_000;

const camel = name => name.replace(/_(\w)/g, (_, c) => c.toUpperCase());
/** The number of a joint in the files, 20 for the middle of the hips, or -1 for a name this page does not know. */
export const jointNumber = name => [...JOINT_NAMES, 'hips'].indexOf(camel(name));

/** What a calculation ends with when somebody presses "cancel". */
export const stopped = () => new EngineError({ code: 'engine_stopped', reason: 'engine_stopped', message: 'somebody stopped it' });
/**
 * Whether the solver never said what it thinks of these files: it did not
 * arrive, broke, was stopped or took too long. Then the same files may well
 * work the next time. A refusal of the solver itself is an answer.
 */
export const unanswered = error => error?.name !== 'EngineError' || error.reason === 'too_long' || Object.hasOwn(ENGINE_REASONS, error.reason);

export class AnyEngine {
  constructor(engine = new Engine()) { this.engine = engine; }

  /** Gives act a signal that also ends the work when it takes too long. */
  async run(act, signal) {
    const both = new AbortController(), stop = () => both.abort(signal.reason);
    let late = false;
    const timer = setTimeout(() => { late = true; both.abort(); }, PATIENCE);
    signal?.addEventListener('abort', stop);
    try { return await act(both.signal); } catch (error) {
      if (late) throw new EngineError({ code: 'too_long', reason: 'too_long', message: 'the calculation took too long' });
      // A solver of an older version: it refuses options that it does not know.
      if (error.code === 'invalid_request' && /unknown field/.test(error.message)) throw new EngineError({ code: 'not_available', reason: 'not_available', message: error.message });
      throw error;
    } finally {
      clearTimeout(timer);
      signal?.removeEventListener('abort', stop);
    }
  }

  /**
   * files are [person, reflection] of one phone in front of a mirror, or one file
   * from each phone. The answer is on the standard body: size and proportions
   * of the person are not in it, and two of them can be laid on each other.
   */
  solve(files, { mirror = false, stature, signal } = {}) {
    return this.run(limit => this.engine.solve(files, { stature, standard: true, mirror, freeClocks: !mirror, signal: limit }), signal);
  }
  export(file, format) { return this.run(signal => this.engine.export(file, format, { signal })); }
  /** Where the attempt differs from the example, or a refusal with a reason. */
  compare(example, attempt, { signal } = {}) { return this.run(limit => this.engine.compare(example, attempt, { signal: limit }), signal).then(comparisonOf); }
  stop() { this.engine.stop(); }
}

/**
 * A comparison as PairPlayer needs it. That counts in steps, one for each matched
 * pair of frames, and the solver in frames of either movement.
 */
export function comparisonOf({ matches, turns, findings, pace = null, tempo, only = [], limits, notes }) {
  const step = ([example, attempt], last = false) => {
    const fits = matches.map(([a, b]) => Math.abs(a - example) + Math.abs(b - attempt)), least = Math.min(...fits);
    return last ? fits.lastIndexOf(least) : fits.indexOf(least);
  };
  const stretch = ({ teacher, learner }) => ({ from: step([teacher[0], learner[0]]), to: step([teacher[1], learner[1]], true) });
  return {
    matched: matches, turns, pace, limits, notes,
    // The first difference of a finding is the clearest one.
    findings: findings.map(finding => ({ ...stretch(finding), at: step(finding.at), limb: finding.limb, joint: jointNumber(finding.differences[0].joint), differences: finding.differences })),
    tempo: tempo.map(part => ({ ...stretch(part), percent: part.percent, limit: part.limit, wait: part.wait ?? 0 })),
    // Whoever does not do it stays at one frame meanwhile.
    only: only.map(part => { const example = part.teacher[1] > part.teacher[0], [from, to] = example ? part.teacher : part.learner; return { ...stretch(part), example, frames: to - from }; }),
  };
}
