# Peticiones para SALE

1. **Conocer el QR o punto antes de pagar en `customer`:** compartir la silla elegida antes del pago; permite preseleccionar quién atendió en cada silla.
2. **`all_payments` con el punto de SALE Cobros:** incluir el punto que recibió cada pago; permite contar los cobros que se teclean directamente en SALE Cobros por silla.
3. **`allow-modals` o confirmación nativa en el marco:** permitir una confirmación accesible dentro del frame; evita borrados accidentales sin depender de `confirm()`.

## Ya resuelta

- **Pase de equipo verificable:** SALE ya revisa el pase de `team` en cada solicitud (`AsTeam`) y da un `member.id` estable por persona. Falta de nuestro lado guardar ese identificador en cada cobro del equipo para construir “Mi día” y el efectivo desde la pantalla del equipo.
