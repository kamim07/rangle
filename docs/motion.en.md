# Human movement without video

This part of rangle records how one person moves, in three dimensions, with ordinary phones, and passes the movement on instead of a video. Everything can run inside the browser of the phone: no server, no account, no network after the first visit. The rest of the documentation is in Japanese; this page is enough to use and to host it.

| You have | You can |
| --- | --- |
| one phone and a flat mirror | record a movement; the reflection serves as the second camera |
| two to four phones, not connected to each other | record with each one and put the files together on one of them |
| a link or a file from somebody else | look at the movement from every side, record your own and see where the two differ |

**Status: a prototype.** It was tested with public recordings of fixed cameras and of two phones, partly against optical markers, with artificial athletes and in Chromium on a computer. Nobody has measured these pages on real phones or before a real mirror yet, and it was not tried in Safari or Firefox. If you do, [the procedure](motion-field-test.md) (Japanese) says how; results are welcome, also bad ones.

## Try it

You need Go 1.27, Node.js 22 and about 300 MB of disk space.

```bash
git clone https://github.com/Hosi121/rangle && cd rangle/apps/web/viewer
npm ci
npm run fetch-pose      # the pose model, 40 MB, from Google
npm run build:static    # writes the folder dist-motion
python3 -m http.server -d dist-motion 8000
```

Open `http://127.0.0.1:8000/`. Browsers allow the camera only on this address or over HTTPS.

To offer it to others, put the content of `dist-motion` on any web server with HTTPS, also in a sub-folder. There is no database and nothing to configure. A visitor who records loads about 59 MB once; somebody who only looks at a movement loads less than 1 MB.

## What it promises, and what not

- **No picture leaves the phone.** The page finds 20 joints in each picture and forgets the picture. Its security policy lets it talk to its own address only, which also stops the usage reports of the pose library.
- **A movement is not anonymous.** People can be recognised by how they move. Ask the person before you pass a movement on, and treat it as personal data.
- **A link contains the movement.** It stands behind the `#`, which browsers do not send to servers. Whoever has the link can see it, and it cannot be taken back.
- **A difference is a measurement, not a mistake.** There is no score. Only differences larger than the measurement can be off are shown, and the page says what it could not measure. With another person as the learner, about one comparison in six matched wrong moments somewhere (measured before the last change of the solver), so look at both figures before you believe it.
- It is not a medical device, and nothing here was tested for diagnosis, for the prevention of injuries or for learning success.

## How exact it is

The tables are in [accuracy](motion-accuracy.md): Japanese, with the English names of the columns at the top. They come from the joints that detectors found in public recordings: people with optical markers before two phones or four fixed cameras, and dancers (AIST++) before fixed cameras. The solver was told neither where the cameras stood nor that their clocks were wrong.

A recording that cannot be trusted is refused with a reason and advice; with a mirror, simulated from two calibrated cameras, that was about every fifth one. Every result carries an estimate of its own error. It is an average, not a limit, and it was too small for two real phones: against optical markers the error was 51 mm in the median and 91 mm at worst, and more than 1.5 times the estimate in 5 of 43 recordings, where 5 % was the aim. Elbows always come out straighter than they were, by about 12 degrees, so do not use angles as numbers. More, in Japanese: [mirror](motion-mirror.md), [free clocks](motion-free-clocks.md), [comparison](motion-compare.md).

It is made for one upright person within about 4 m. Two people in contact, floor work, objects, fingers and faces are out of scope.

## Use the parts in your own software

**In a browser**, with the files of `dist-motion/viewer` on your own address:

```js
import { Engine } from './viewer/engine.js';
const engine = new Engine();
const { motion, report } = await engine.solve(tracks, { stature: 1.7, standard: true }); // tracks: RGK files as Uint8Array
const difference = await engine.compare(teacher, motion);
const bvh = await engine.export(motion, 'bvh'); // or csv, trc, vrma, glb
```

`mirror: true` takes two tracks, the person and the reflection. `freeClocks: true` is for phones that never compared their clocks; tell the solver what each clock showed, or two takes of one movement can be mistaken for each other ([which clock](motion-format.en.md#which-clock)). Errors carry a `reason`; the words for it, in Japanese and English, are in [`testdata/motion/reasons.json`](../testdata/motion/reasons.json).

**A figure in any page:**

```html
<script type="module" src="./viewer/motion-embed.js"></script>
<rangle-motion src="movement.rgm" style="height:480px"></rangle-motion>
```

**On the command line or as a service** that stores nothing:

```bash
go run ./cmd/rangle-motion solve -stature 1.7 -o movement.rgm a.rgk b.rgk c.rgk
go run ./cmd/rangle-motion solve -mirror -stature 1.7 -o movement.rgm person.rgk reflection.rgk
go run ./cmd/rangle-motion solve -free-clocks -stature 1.7 -o movement.rgm a.rgk b.rgk
go run ./cmd/rangle-motion compare -text teacher.rgm learner.rgm
go run ./cmd/rangle-motion export -format bvh movement.rgm > movement.bvh
go run ./cmd/rangle-motion serve    # POST /v1/solve
```

**In Go**, package [`motion`](../motion) with a [runnable example](../motion/example_test.go). **In Python**, [`clients/python/rgm.py`](../clients/python/rgm.py), one file that reads and writes both formats and needs nothing but the standard library.

You can use another pose detector: write its joints into the [track format](motion-format.en.md). The format is documented completely, with test files that every reader has to pass.

## Languages

The words of the page are lists in `apps/web/viewer/src`. All of them were written by a machine, and no native speaker has checked them. Corrections are the easiest way to help.

## Licence

The code is under the [MIT licence](../LICENSE). The pose model (BlazePose GHUM 3D) and its runtime (MediaPipe) are by Google, under the Apache License 2.0. AIST++ annotations are by Google LLC, CC BY 4.0; none of that data is in this repository.
