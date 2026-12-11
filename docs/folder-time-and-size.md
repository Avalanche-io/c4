# What a folder's time and size mean in a c4m

Every line of a c4m states a mode, a time, a size, a name and a C4 ID. For a
folder, two of those fields work differently from a file's:

- **Its time is its own.** It is the folder's modification time, as the
  filesystem reports it, and nothing else. It is never worked out from the
  files inside the folder: a folder holding a file from last week can be
  dated last month. A folder whose time is unknown is written `-` (null), and
  it stays null; no tool fills it from the folder's contents.
- **Its size is derived.** It is the sum of the sizes of everything under the
  folder, plus the bytes of the c4m listings that describe the folder and
  each folder below it. An empty folder is `0`. The size is `-` (null) only
  when it can't be worked out: something under the folder has a null size,
  or the listing of what's in the folder isn't in this c4m.

A null time is valid but rare. It belongs where a time is deliberately left
out (for example, a c4m meant to identify a tree without caring when a
folder changed), or in a quick scan that has recorded what each entry is
but not yet its other details. A c4m made by an ordinary scan or operation
states its times.

The four cases below were run on one small tree. The C4 IDs are real; each
one changes if any field on any line under it changes.

## 1. A plain scan

```
$ c4 id project/
-rw-r--r-- 2025-03-02T10:00:00Z 7 README c43L4CeMfAyGhcWhQuz4wwG7XiEdVkYnK1dApc8TDAMH11KeLYpmkZk5EfCQSR6R8S9LNPoJkQErg2rhwkvd27qyZ4
drwxr-xr-x 2025-03-02T10:00:00Z 139 notes/ c44nubkkiHHpaJgXZWAPUAZQDpAEmj7YZvvXHheyHqa2KbsX14f2z29T78P8ERJbNHCyNxPszvWMWtXpFvwZLxcnsz
  -rw-r--r-- 2025-03-02T10:00:00Z 5 todo.txt c45aD8MTZJoTYcqFepn6hW9f8DwJAD5MDNrjQuXediMWa5oeFLKNsBTW4HU86Hh8gaJNSSt6GEBw5ppo1MdCnuXHBz
drwxr-xr-x 2025-03-05T08:00:00Z 0 renders/ c459dsjfscH38cYeXXYogktxf4Cd9ibshE3BHUo6a58hBXmRQdZrAkZzsWcbWtDg5oQstpDuni4Hirj75GEmTc1sFT
drwxr-xr-x 2025-02-28T11:00:00Z 275 shots/ c42T47fX7ZMwgQz1UaHsuHVrdvH8PtYEm93VerpfFL6SrRQ3mVfZBSazi6Lqt3gVZpM8xNrUYPnCbLYRj4Y249jBHR
  drwxr-xr-x 2025-03-01T12:00:00Z 141 sh010/ c42snhJjremgPDiqTdKaEFrWceQpwPVb58LEfoSdEMFKM6vtJVtLaMfRZxGrBt996NwxSd7TjyG1rFAMafjEKLqGrt
    -rw-r--r-- 2025-03-01T09:00:00Z 6 plate.exr c45n6hXn8Wfb2Y7NViAD37DHZrsbTcsX7N9vBihAfqumeSRwEaPpPw1NaT72VXv7DRShX1Q9C8KXAq6jW5AmhDwbLb
```

- `shots/` is dated 2025-02-28, earlier than the `sh010/` folder inside it.
  That's the time the filesystem gives `shots/` itself.
- `shots/` is 275 bytes: `plate.exr`'s 6 bytes, plus the 135-byte listing
  of `sh010/` (so `sh010/` is 141), plus `shots/`'s own 134-byte listing.

## 2. A folder dated the epoch is null

A time inside the first second of 1970 (the Unix epoch) reads as null. Here
`shots/` in a copy of the tree is set to it:

```
$ TZ=UTC touch -t 197001010000 epoch/shots
$ c4 id epoch/
-rw-r--r-- 2025-03-02T10:00:00Z 7 README c43L4CeMfAyGhcWhQuz4wwG7XiEdVkYnK1dApc8TDAMH11KeLYpmkZk5EfCQSR6R8S9LNPoJkQErg2rhwkvd27qyZ4
drwxr-xr-x 2025-03-02T10:00:00Z 139 notes/ c44nubkkiHHpaJgXZWAPUAZQDpAEmj7YZvvXHheyHqa2KbsX14f2z29T78P8ERJbNHCyNxPszvWMWtXpFvwZLxcnsz
  -rw-r--r-- 2025-03-02T10:00:00Z 5 todo.txt c45aD8MTZJoTYcqFepn6hW9f8DwJAD5MDNrjQuXediMWa5oeFLKNsBTW4HU86Hh8gaJNSSt6GEBw5ppo1MdCnuXHBz
drwxr-xr-x 2025-03-05T08:00:00Z 0 renders/ c459dsjfscH38cYeXXYogktxf4Cd9ibshE3BHUo6a58hBXmRQdZrAkZzsWcbWtDg5oQstpDuni4Hirj75GEmTc1sFT
drwxr-xr-x - 275 shots/ c42T47fX7ZMwgQz1UaHsuHVrdvH8PtYEm93VerpfFL6SrRQ3mVfZBSazi6Lqt3gVZpM8xNrUYPnCbLYRj4Y249jBHR
  drwxr-xr-x 2025-03-01T12:00:00Z 141 sh010/ c42snhJjremgPDiqTdKaEFrWceQpwPVb58LEfoSdEMFKM6vtJVtLaMfRZxGrBt996NwxSd7TjyG1rFAMafjEKLqGrt
    -rw-r--r-- 2025-03-01T09:00:00Z 6 plate.exr c45n6hXn8Wfb2Y7NViAD37DHZrsbTcsX7N9vBihAfqumeSRwEaPpPw1NaT72VXv7DRShX1Q9C8KXAq6jW5AmhDwbLb
```

- `shots/` is written `-`, and its size and C4 ID are unchanged: they come
  from what's inside it, and that didn't change.
- The C4 ID of `epoch/` as a whole does differ from `project/`'s, because
  the `shots/` line in its listing differs.
- Through 1.0.26 this scan wrote `shots/` with the newest time inside it,
  `2025-03-01T12:00:00Z`, a time the folder never had.
- `c4 patch` creates a folder recorded `-` at the epoch, so a scan of the
  result reads `-` again and gives the same C4 ID.

## 3. An empty folder

`renders/` above is empty. Its size is `0`, its time is its own
(2025-03-05), and its C4 ID,
`c459dsjfscH38cYeXXYogktxf4Cd9ibshE3BHUo6a58hBXmRQdZrAkZzsWcbWtDg5oQstpDuni4Hirj75GEmTc1sFT`,
is the C4 ID of an empty listing. Every empty folder has that C4 ID.

## 4. A metadata scan and a structure scan

`-m m` reads each entry's metadata without hashing file content, so every
C4 ID is `-`:

```
$ c4 id -m m project/
-rw-r--r-- 2025-03-02T10:00:00Z 7 README -
drwxr-xr-x 2025-03-02T10:00:00Z 50 notes/ -
  -rw-r--r-- 2025-03-02T10:00:00Z 5 todo.txt -
drwxr-xr-x 2025-03-05T08:00:00Z 0 renders/ -
drwxr-xr-x 2025-02-28T11:00:00Z 96 shots/ -
  drwxr-xr-x 2025-03-01T12:00:00Z 52 sh010/ -
    -rw-r--r-- 2025-03-01T09:00:00Z 6 plate.exr -
```

- Folder times are the folders' own, as in a full scan.
- Folder sizes are smaller than in case 1, because each listing line ends
  in `-` rather than a 90-character C4 ID.

`-m s` records only what each entry is:

```
$ c4 id -m s project/
- - - README -
- - - notes/ -
  - - - todo.txt -
- - 0 renders/ -
- - - shots/ -
  - - - sh010/ -
    - - - plate.exr -
```

- Every time is null, and stays null.
- Every size is null except the empty folder's, which is known to be `0`.
- A later metadata scan states the times and sizes.

The format's rules are in `c4m/SPECIFICATION.md` ("Directory Sizes",
"Nil-Infectious Propagation", "Directory Timestamps") and
`c4m/C4M-STANDARD.md` (4.3, 4.3.1).
