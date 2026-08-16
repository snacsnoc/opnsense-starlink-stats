<?php

namespace OPNsense\Starlink;

use OPNsense\Base\IndexController as OPNsenseIndexController;

class IndexController extends OPNsenseIndexController
{
    public function indexAction(): array
    {
        $this->view->pick('OPNsense/Starlink/index');
        $this->view->generalForm = $this->getForm('general');
        return [];
    }
}
