package migrador_test

import (
	"context"
	"sync"
	"testing"

	"github.com/zara-te05/Marga/internal/datos/migrador"
	"github.com/zara-te05/Marga/internal/datos/proyecto"
	"github.com/zara-te05/Marga/tests/apoyo/pruebabd"
)

// La app y la terminal pueden llegar a la vez a una base nueva: las dos crean las tablas de Marga
// y ninguna debe fallar (en PostgreSQL, IF NOT EXISTS no alcanza).
func TestVariosEstrenanLaBase(t *testing.T) {
	ctx := context.Background()
	for range 8 {
		url := pruebabd.Nueva(t)
		var listos, fin sync.WaitGroup
		salida := make(chan struct{})
		for range 6 {
			m, err := migrador.Abrir(ctx, proyecto.Entorno{URL: url, Motor: "postgresql"})
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			listos.Add(1)
			fin.Go(func() {
				listos.Done()
				<-salida
				if _, err := m.AceptarEsquema(ctx); err != nil {
					t.Error(err)
				}
			})
		}
		listos.Wait()
		close(salida)
		fin.Wait()
	}
}
