package hostrecovery

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

const dataExchangePrefix = ".zwai-data-exchange-"

func orientData(id DataIdentity, wantLive, wantOther FileID, allowDiscarded bool) error {
	parent, live, other, err := openDataSlots(id)
	if err != nil {
		return err
	}
	defer parent.Close()
	spare := dataExchangePrefix + id.Trial.Token
	if live == spare {
		return errors.New("private exchange name overlaps the live data path")
	}
	liveID, err := readOptionalDataID(parent, live)
	if err != nil {
		return err
	}
	otherID, err := readOptionalDataID(parent, other)
	if err != nil {
		return err
	}
	spareID, err := readOptionalDataID(parent, spare)
	if err != nil {
		return err
	}
	liveReady := sameDataID(liveID, wantLive)
	otherReady := sameDataID(otherID, wantOther)
	liveSwapped := sameDataID(liveID, wantOther)
	otherSwapped := sameDataID(otherID, wantLive)
	switch {
	case spareID.Ino == 0:
		switch {
		case liveReady && (otherReady || (allowDiscarded && otherID.Ino == 0)):
			return parent.Sync()
		case liveSwapped && otherSwapped:
			err := unix.Renameat2(int(parent.Fd()), live, int(parent.Fd()), other, unix.RENAME_EXCHANGE)
			if err == nil {
				return parent.Sync()
			}
			if !errors.Is(err, unix.EINVAL) && !errors.Is(err, unix.EOPNOTSUPP) {
				return fmt.Errorf("atomically exchange host data: %w", err)
			}
			return finishDataMoves(parent, [][2]string{{live, spare}, {other, live}, {spare, other}})
		}
	case liveID.Ino == 0:
		switch {
		case sameDataID(spareID, wantLive) && otherReady:
			return finishDataMoves(parent, [][2]string{{spare, live}})
		case sameDataID(spareID, wantOther) && otherSwapped:
			return finishDataMoves(parent, [][2]string{{other, live}, {spare, other}})
		}
	case otherID.Ino == 0:
		switch {
		case sameDataID(spareID, wantOther) && liveReady:
			return finishDataMoves(parent, [][2]string{{spare, other}})
		case sameDataID(spareID, wantLive) && liveSwapped:
			return finishDataMoves(parent, [][2]string{{live, other}, {spare, live}})
		}
	}
	return errors.New("host data slots do not match their durable identities")
}

func readOptionalDataID(parent *os.File, name string) (FileID, error) {
	id, err := readDataID(parent, name)
	if errors.Is(err, os.ErrNotExist) {
		return FileID{}, nil
	}
	return id, err
}

// finishDataMoves runs only under the supervisor's exclusive launch guard.
// The durable trial identifies both trees, even if the live name is missing.
// Sync before resuming a move a previous process may have left unsynced.
func finishDataMoves(parent *os.File, moves [][2]string) error {
	if err := parent.Sync(); err != nil {
		return err
	}
	fd := int(parent.Fd())
	for _, move := range moves {
		if err := unix.Renameat2(fd, move[0], fd, move[1], unix.RENAME_NOREPLACE); err != nil {
			return fmt.Errorf("move host data %q to %q: %w", move[0], move[1], err)
		}
		if err := parent.Sync(); err != nil {
			return fmt.Errorf("sync host data move %q to %q: %w", move[0], move[1], err)
		}
	}
	return nil
}
