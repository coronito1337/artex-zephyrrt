package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// secure_blobs stores encrypted blobs (OOB bodies/transcripts, skill snapshots,
// source item bodies). The blob payload is sealed with the deployment secret key
// before it is written; a database dump alone never exposes it.
var blobSecretColumn = secretColumn{table: "secure_blobs", col: "data"}

// ErrBlobNotFound is returned when a blob ref does not exist.
var ErrBlobNotFound = errors.New("blob not found")

func sealBlob(data []byte) (string, error) {
	// The "v1:" prefix keeps even an empty payload non-empty so it is encrypted.
	plain := "v1:" + base64.StdEncoding.EncodeToString(data)
	return sealSecret(blobSecretColumn, plain)
}

func openBlob(sealed string) ([]byte, error) {
	plain, err := openSecret(blobSecretColumn, sealed)
	if err != nil {
		return nil, err
	}
	plain = strings.TrimPrefix(plain, "v1:")
	if plain == "" {
		return []byte{}, nil
	}
	return base64.StdEncoding.DecodeString(plain)
}

// PutBlob seals data and stores it under ref. It returns the plaintext SHA-256
// and byte length. Re-putting the same ref replaces the blob.
func (d *DB) PutBlob(ctx context.Context, ref, kind string, data []byte) (sha string, size int, err error) {
	sealed, err := sealBlob(data)
	if err != nil {
		return "", 0, err
	}
	sum := sha256.Sum256(data)
	sha = hex.EncodeToString(sum[:])
	_, err = d.ExecContext(ctx, `
INSERT INTO secure_blobs(ref, kind, data, size_bytes, sha256)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (ref) DO UPDATE SET kind=EXCLUDED.kind, data=EXCLUDED.data,
    size_bytes=EXCLUDED.size_bytes, sha256=EXCLUDED.sha256, created_at=now()`,
		ref, kind, sealed, len(data), sha)
	if err != nil {
		return "", 0, fmt.Errorf("put blob: %w", err)
	}
	return sha, len(data), nil
}

// GetBlob returns the plaintext of a blob.
func (d *DB) GetBlob(ctx context.Context, ref string) ([]byte, error) {
	var sealed string
	err := d.QueryRowContext(ctx, `SELECT data FROM secure_blobs WHERE ref=$1`, ref).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrBlobNotFound
	}
	if err != nil {
		return nil, err
	}
	return openBlob(sealed)
}

// GetBlobMeta returns size/sha/kind without decrypting the body.
func (d *DB) GetBlobMeta(ctx context.Context, ref string) (kind string, size int, sha string, err error) {
	err = d.QueryRowContext(ctx, `SELECT kind, size_bytes, sha256 FROM secure_blobs WHERE ref=$1`, ref).Scan(&kind, &size, &sha)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, "", ErrBlobNotFound
	}
	return kind, size, sha, err
}

// DeleteBlob removes a blob; a missing ref is not an error.
func (d *DB) DeleteBlob(ctx context.Context, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return nil
	}
	_, err := d.ExecContext(ctx, `DELETE FROM secure_blobs WHERE ref=$1`, ref)
	return err
}

// DeleteBlobTx removes a blob inside a transaction.
func deleteBlobTx(ctx context.Context, tx *sql.Tx, ref string) error {
	if strings.TrimSpace(ref) == "" {
		return nil
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM secure_blobs WHERE ref=$1`, ref)
	return err
}

type blobMeta struct {
	Size      int
	SHA256    string
	CreatedAt time.Time
}
